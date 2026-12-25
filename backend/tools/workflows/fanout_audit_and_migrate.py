"""Kanri Domain Fanout Audit & Isolated Migration Workflow.

Implements the three-phase sharded fanout and structured handoff protocol from
`.agents/skills/kanri-domain-fanout/SKILL.md` for `run_workflow`:

  Phase 1 (Parallel Read-Only Reconnaissance):
    Uses `type_name="research"` with lightweight `flash` tier agents to scan
    extension leaf directories and client workspaces (`backend/extensions/`,
    `web/`, `desktop-win/`) for consumers still coupled to legacy
    `domains/library/locks` collaborative-lock contracts or bare
    `Y.Text("codemirror")` CRDT bindings.

  Phase 2 (Isolated Disjoint-Scope Execution):
    Launches parallel writer agents with `workspace="branch"` over mathematically
    disjoint write scopes (strictly forbidding global convergence files such as
    `catalog_gen.go` and `surface-lock.json`), runs local scoped fast tests,
    collects strict `status / summary / evidence / nextSteps / blocker` handoffs,
    and captures diffs before ephemeral branch workspaces are cleaned up.

  Phase 3 (Independent Convergence Verification):
    Runs deterministic boundary checks plus an independent Verifier agent to
    audit every branch diff for out-of-bounds edits and emit a topological merge
    order and complete `make gate-auto` verification checklist.

Supported `Args` keys (all optional):
  stop_after_phase (int): 1 (audit only), 2 (audit + migrate), or 3 (full, default 3).
  shard_mode (str): "adaptive" (default), "domain_group", or "all_leaves".
  scopes (list[str]): Explicit repository-relative Phase 1 scopes overriding auto-discovery.
  phase1_report_path (str): Optional path to a previously generated Phase 1 JSON report;
      when set, Phase 1 is loaded directly so reviewed Phase 2/3 can resume without re-scanning.
  phase2_scopes (list[str]): Optional allowlist of repository-relative write scopes to execute
      in Phase 2 (skips preserve-only scopes while keeping them visible to Phase 3).
  prior_phase2_records_path (str): Optional path to previously completed Phase 2 shard records
      JSON (list[dict]) for resumable Ralph wave execution; scopes already present are merged
      and skipped in Phase 2 while still audited by Phase 3.
  shard_instructions (dict[str, str]): Optional per-scope migration instructions injected
      into Phase 2 worker prompts.
  migration_goal (str): Custom migration directive for Phase 2 workers.
  phase1_model (str): Model tier for Phase 1 research agents (default "flash").
  phase2_model (str): Model tier for Phase 2 writer agents (default "inherit").
  phase3_model (str): Model tier for Phase 3 verifier agent (default "inherit").
  phase1_concurrency (int): Max concurrent Phase 1 agents per batch (default 7).
  phase2_concurrency (int): Max concurrent Phase 2 agents per batch (default 4).
  export_patches (bool): Capture and persist branch diffs under `.agents/scratch/`
      during Phase 2 before branch cleanup (default True).
  report_path (str): Optional repo-relative or absolute path to write the JSON report.
  phase1_budget (dict): {"max_tokens", "max_agents", "max_seconds"}.
  phase2_budget (dict): {"max_tokens", "max_agents", "max_seconds"}.
  phase3_budget (dict): {"max_tokens", "max_agents", "max_seconds"}.
"""

import json
import pathlib
import re
from typing import Any

# ---------------------------------------------------------------------------
# Contracts & JSON Schemas
# ---------------------------------------------------------------------------

PHASE1_SCHEMA: dict[str, Any] = {
    "type": "object",
    "properties": {
        "scope": {
            "type": "string",
            "description": "Assigned repository-relative scope identifier.",
        },
        "coupledFiles": {
            "type": "array",
            "items": {"type": "string"},
            "description": (
                "Repository-relative paths within this scope referencing "
                "domains/library/locks legacy collaborative-lock contracts "
                "or bare Y.Text('codemirror') contracts."
            ),
        },
        "spiEdges": {
            "type": "array",
            "items": {"type": "string"},
            "description": (
                "Explicit SPI, HTTP, runtimecfg, datastore, or CRDT coupling edges "
                "formatted as '<source> -> <target>: <contract-or-endpoint>'."
            ),
        },
        "riskNotes": {
            "type": "string",
            "description": (
                "Concise risk notes distinguishing legacy collab debt vs active "
                "binary checkout lock contracts, false-positive exclusions, and "
                "migration caveats."
            ),
        },
    },
    "required": ["scope", "coupledFiles", "spiEdges", "riskNotes"],
    "additionalProperties": False,
}

PHASE2_HANDOFF_SCHEMA: dict[str, Any] = {
    "type": "object",
    "properties": {
        "status": {
            "type": "string",
            "enum": ["continue", "complete", "blocked"],
            "description": "Structured Ralph/fanout handoff state.",
        },
        "summary": {
            "type": "string",
            "description": "Exact modules modified and semantic changes landed in this shard.",
        },
        "evidence": {
            "type": "string",
            "description": (
                "Exact local test commands run, pass/fail counts, and diff summary "
                "(mandatory when status is complete)."
            ),
        },
        "nextSteps": {
            "type": "array",
            "items": {"type": "string"},
            "description": (
                "Exact remaining modules/tasks for next round "
                "(mandatory when status is continue; empty list when complete)."
            ),
        },
        "blocker": {
            "type": "string",
            "description": (
                "Concrete blocker reason and file:line location when status is blocked; "
                "empty string otherwise."
            ),
        },
    },
    "required": ["status", "summary", "evidence", "nextSteps", "blocker"],
    "additionalProperties": False,
}

PHASE2_DIFF_CAPTURE_SCHEMA: dict[str, Any] = {
    "type": "object",
    "properties": {
        "changedFiles": {
            "type": "array",
            "items": {"type": "string"},
            "description": "Exact repository-relative paths from git status / git diff --name-only.",
        },
        "diffStat": {
            "type": "string",
            "description": "Verbatim output of `git diff --stat` plus untracked file summary.",
        },
        "unifiedDiff": {
            "type": "string",
            "description": "Complete unified diff patch so branch changes survive ephemeral cleanup.",
        },
    },
    "required": ["changedFiles", "diffStat", "unifiedDiff"],
    "additionalProperties": False,
}

PHASE3_VERIFY_SCHEMA: dict[str, Any] = {
    "type": "object",
    "properties": {
        "verdict": {
            "type": "string",
            "enum": ["pass", "needs_fix", "blocked"],
        },
        "boundaryViolations": {
            "type": "array",
            "items": {
                "type": "object",
                "properties": {
                    "scope": {"type": "string"},
                    "file": {"type": "string"},
                    "reason": {"type": "string"},
                },
                "required": ["scope", "file", "reason"],
                "additionalProperties": False,
            },
        },
        "handoffIssues": {
            "type": "array",
            "items": {"type": "string"},
        },
        "mergeOrder": {
            "type": "array",
            "items": {
                "type": "object",
                "properties": {
                    "step": {"type": "integer"},
                    "scope": {"type": "string"},
                    "dependsOn": {"type": "array", "items": {"type": "string"}},
                    "action": {"type": "string"},
                },
                "required": ["step", "scope", "dependsOn", "action"],
                "additionalProperties": False,
            },
        },
        "gateAutoChecklist": {
            "type": "array",
            "items": {
                "type": "object",
                "properties": {
                    "workspace": {"type": "string"},
                    "command": {"type": "string"},
                    "purpose": {"type": "string"},
                },
                "required": ["workspace", "command", "purpose"],
                "additionalProperties": False,
            },
        },
        "summary": {"type": "string"},
    },
    "required": [
        "verdict",
        "boundaryViolations",
        "handoffIssues",
        "mergeOrder",
        "gateAutoChecklist",
        "summary",
    ],
    "additionalProperties": False,
}

# ---------------------------------------------------------------------------
# Constants & Boundary Guards
# ---------------------------------------------------------------------------

CANDIDATE_SIGNAL_RE = re.compile(
    r"("
    r"domains/library/locks|domains\.locks|locks\.(?:checker|store|coordinator)|"
    r"library\.collab|kb_collab|CheckWriteAllowed|AcquireNodeLock|RenewNodeLock|"
    r"ReleaseNodeLock|LockCheckResult|LockLease|NodeLock|CheckoutLock|"
    r"/locks\b|/lock\b|codemirror|Y\.Text|getText\s*\(|y-codemirror|"
    r"KanriYjsProvider|collab/(?:session|ws|archive|presence)|"
    r"collab\.(?:engine|coordinator)|collab_docs|collab_updates"
    r")",
    re.IGNORECASE,
)

SCANNABLE_EXTS = {
    ".go",
    ".ts",
    ".tsx",
    ".js",
    ".jsx",
    ".mjs",
    ".cjs",
    ".json",
    ".yaml",
    ".yml",
    ".md",
}

IGNORED_DIR_NAMES = {
    ".git",
    ".cache",
    "dist",
    "node_modules",
    "testdata",
    ".vite",
    "coverage",
}

FORBIDDEN_GLOBAL_SUFFIXES = (
    "/catalog_gen.go",
    "/surface-lock.json",
    "/openapi.generated.json",
    "/profile.json",
    "/api-generated.d.ts",
    "/generated.d.ts",
)

FORBIDDEN_GLOBAL_EXACT = {
    "backend/go.mod",
    "backend/go.sum",
    "backend/kernel/go.mod",
    "backend/contracts/go.mod",
    "backend/docs/specs/surface-lock.json",
    "backend/extensions/catalog/serverfull/catalog_gen.go",
    "backend/extensions/catalog/serverfull/openapi.generated.json",
    "web/src/lib/api/generated.d.ts",
    "console/src/lib/api-generated.d.ts",
}

FORBIDDEN_GLOBAL_PREFIXES = (
    "backend/extensions/catalog/",
    "backend/extensions/assemble/",
)

NON_MIGRATABLE_SHARDS = {
    "backend/extensions/assemble+catalog",
    "backend/extensions/assemble",
    "backend/extensions/catalog",
}

DEFAULT_MIGRATION_GOAL = (
    "Decouple legacy collaborative-editing assumptions attached to `domains/library/locks` "
    "(stale collab errors/config/comments/routing) from binary checkout lock contracts, "
    "and migrate bare `Y.Text(\"codemirror\")` bindings onto mode-aware `domains/collab/engine` "
    "multi-modal CRDT contracts (`Y.XmlFragment(\"blocks\")` + `Y.Map(\"pageMeta\")` for "
    "Cloud Docs, explicit `codemirror` mode for code/plain text, and server-authoritative "
    "`SyncStep1 -> SyncStep2` handshake)."
)

# ---------------------------------------------------------------------------
# Discovery & Sharding Helpers
# ---------------------------------------------------------------------------


def _norm_rel(path: pathlib.Path, root: pathlib.Path) -> str:
    return path.relative_to(root).as_posix()


def _dir_has_signal(directory: pathlib.Path) -> bool:
    if not directory.exists():
        return False
    for entry in directory.rglob("*"):
        if not entry.is_file() or entry.suffix.lower() not in SCANNABLE_EXTS:
            continue
        if any(part in IGNORED_DIR_NAMES for part in entry.parts):
            continue
        try:
            text = entry.read_text(encoding="utf-8", errors="ignore")
        except OSError:
            continue
        if CANDIDATE_SIGNAL_RE.search(text):
            return True
    return False


def _discover_extension_leaves(repo_root: pathlib.Path) -> list[pathlib.Path]:
    ext_root = repo_root / "backend" / "extensions"
    if not ext_root.exists():
        return []
    return sorted(p.parent for p in ext_root.rglob("extension.json"))


def discover_phase1_shards(
    repo_root: pathlib.Path,
    shard_mode: str = "adaptive",
    explicit_scopes: list[str] | None = None,
) -> list[dict[str, Any]]:
    """Build disjoint Phase 1 audit shards covering backend/extensions/, web/, desktop-win/."""
    if explicit_scopes:
        shards: list[dict[str, Any]] = []
        for raw in explicit_scopes:
            clean = raw.strip().strip("/").replace("\\", "/")
            if not clean:
                continue
            shards.append(
                {
                    "scope": clean,
                    "paths": [clean],
                    "workspace": _infer_workspace(clean),
                    "kind": "explicit",
                }
            )
        return shards

    shards = []
    leaves = _discover_extension_leaves(repo_root)

    # 1. backend/extensions/
    if shard_mode == "all_leaves":
        for leaf in leaves:
            rel = _norm_rel(leaf, repo_root)
            shards.append(
                {
                    "scope": rel,
                    "paths": [rel],
                    "workspace": "backend",
                    "kind": "leaf",
                }
            )
    elif shard_mode == "domain_group":
        grouped: dict[str, list[str]] = {}
        for leaf in leaves:
            rel = _norm_rel(leaf, repo_root)
            parts = rel.split("/")
            # backend/extensions/domains/<group>/<leaf> -> group key
            if len(parts) >= 4 and parts[2] == "domains":
                key = "/".join(parts[:4])
            else:
                key = "/".join(parts[:3])
            grouped.setdefault(key, []).append(rel)
        for key in sorted(grouped):
            shards.append(
                {
                    "scope": key,
                    "paths": grouped[key],
                    "workspace": "backend",
                    "kind": "group",
                }
            )
    else:
        # "adaptive": dedicated shard per signal-bearing leaf + sweep shard for remaining leaves
        sweep_backend_paths: list[str] = []
        for leaf in leaves:
            rel = _norm_rel(leaf, repo_root)
            if _dir_has_signal(leaf):
                shards.append(
                    {
                        "scope": rel,
                        "paths": [rel],
                        "workspace": "backend",
                        "kind": "leaf",
                    }
                )
            else:
                sweep_backend_paths.append(rel)
        if sweep_backend_paths:
            shards.append(
                {
                    "scope": "backend/extensions/<remaining-leaves-sweep>",
                    "paths": sweep_backend_paths,
                    "workspace": "backend",
                    "kind": "sweep",
                }
            )

    # Always audit assemble + catalog for static SPI wiring & profile boundaries.
    wiring_paths = [
        p
        for p in ("backend/extensions/assemble", "backend/extensions/catalog")
        if (repo_root / p).exists()
    ]
    if wiring_paths:
        shards.append(
            {
                "scope": "backend/extensions/assemble+catalog",
                "paths": wiring_paths,
                "workspace": "backend",
                "kind": "wiring",
            }
        )

    # 2. web/
    web_root = repo_root / "web"
    web_src = web_root / "src"
    if web_src.exists():
        if shard_mode == "domain_group":
            shards.append(
                {
                    "scope": "web/src/features",
                    "paths": ["web/src/features"],
                    "workspace": "web",
                    "kind": "group",
                }
            )
            other_web = [
                _norm_rel(d, repo_root)
                for d in sorted(web_src.iterdir())
                if d.is_dir() and d.name != "features"
            ]
            if other_web:
                shards.append(
                    {
                        "scope": "web/src/<core-layers>",
                        "paths": other_web,
                        "workspace": "web",
                        "kind": "group",
                    }
                )
        else:
            web_sweep: list[str] = []
            features_dir = web_src / "features"
            if features_dir.exists():
                for feat in sorted(p for p in features_dir.iterdir() if p.is_dir()):
                    rel = _norm_rel(feat, repo_root)
                    if shard_mode == "all_leaves" or _dir_has_signal(feat):
                        shards.append(
                            {
                                "scope": rel,
                                "paths": [rel],
                                "workspace": "web",
                                "kind": "web_feature",
                            }
                        )
                    else:
                        web_sweep.append(rel)

            for core_name in ("lib", "stores"):
                core_dir = web_src / core_name
                if core_dir.exists():
                    rel = _norm_rel(core_dir, repo_root)
                    if shard_mode == "all_leaves" or _dir_has_signal(core_dir):
                        shards.append(
                            {
                                "scope": rel,
                                "paths": [rel],
                                "workspace": "web",
                                "kind": "web_core",
                            }
                        )
                    else:
                        web_sweep.append(rel)

            for misc in sorted(web_src.iterdir()):
                if misc.name in {"features", "lib", "stores"}:
                    continue
                web_sweep.append(_norm_rel(misc, repo_root))

            if web_sweep:
                shards.append(
                    {
                        "scope": "web/src/<remaining-sweep>",
                        "paths": web_sweep,
                        "workspace": "web",
                        "kind": "sweep",
                    }
                )

    # 3. desktop-win/
    desktop_root = repo_root / "desktop-win"
    if desktop_root.exists():
        desktop_internal = desktop_root / "internal"
        desktop_frontend = desktop_root / "frontend" / "src"
        desktop_cmd = desktop_root / "cmd"
        if desktop_internal.exists():
            internal_paths = ["desktop-win/internal"]
            if desktop_cmd.exists():
                internal_paths.append("desktop-win/cmd")
            shards.append(
                {
                    "scope": "desktop-win/internal",
                    "paths": internal_paths,
                    "workspace": "desktop-win",
                    "kind": "desktop_go",
                }
            )
        if desktop_frontend.exists():
            shards.append(
                {
                    "scope": "desktop-win/frontend/src",
                    "paths": ["desktop-win/frontend/src"],
                    "workspace": "desktop-win",
                    "kind": "desktop_frontend",
                }
            )

    return shards


def _infer_workspace(scope: str) -> str:
    if scope.startswith("backend/"):
        return "backend"
    if scope.startswith("web/"):
        return "web"
    if scope.startswith("desktop-win/"):
        return "desktop-win"
    if scope.startswith("console/"):
        return "console"
    return "repo"


def _chunked(items: list[Any], size: int) -> list[list[Any]]:
    size = max(1, int(size))
    return [items[i : i + size] for i in range(0, len(items), size)]


def _is_forbidden_global_file(rel_path: str) -> str | None:
    clean = rel_path.replace("\\", "/").lstrip("./")
    if clean in FORBIDDEN_GLOBAL_EXACT:
        return f"Forbidden global convergence file: {clean}"
    for prefix in FORBIDDEN_GLOBAL_PREFIXES:
        if clean.startswith(prefix):
            return f"Forbidden global convergence prefix ({prefix}): {clean}"
    for suffix in FORBIDDEN_GLOBAL_SUFFIXES:
        if clean.endswith(suffix):
            return f"Forbidden generated/global suffix ({suffix}): {clean}"
    return None


def _path_within_scope(rel_path: str, allowed_prefixes: list[str]) -> bool:
    clean = rel_path.replace("\\", "/").lstrip("./")
    for prefix in allowed_prefixes:
        p = prefix.replace("\\", "/").strip("/")
        if clean == p or clean.startswith(p + "/"):
            return True
    return False


def _derive_write_scope_for_file(rel_path: str) -> str | None:
    """Map an individual file discovered in a sweep shard to its tightest leaf/feature dir."""
    clean = rel_path.replace("\\", "/").lstrip("./")
    if _is_forbidden_global_file(clean):
        return None
    parts = clean.split("/")
    if len(parts) >= 5 and parts[:3] == ["backend", "extensions", "domains"]:
        return "/".join(parts[:5])
    if len(parts) >= 4 and parts[:2] == ["backend", "extensions"] and parts[2] in {
        "integrations",
        "platform",
        "system",
    }:
        return "/".join(parts[:4])
    if len(parts) >= 4 and parts[:3] == ["web", "src", "features"]:
        return "/".join(parts[:4])
    if len(parts) >= 3 and parts[:2] == ["web", "src"]:
        return "/".join(parts[:3])
    if len(parts) >= 3 and parts[:2] == ["desktop-win", "internal"]:
        return "/".join(parts[:3])
    if len(parts) >= 3 and parts[:2] == ["desktop-win", "frontend"]:
        return "desktop-win/frontend/src"
    return "/".join(parts[:-1]) if len(parts) > 1 else clean


def assert_disjoint_write_scopes(shards: list[dict[str, Any]]) -> None:
    """Guarantee no two Phase 2 shards own overlapping path prefixes."""
    entries: list[tuple[str, str]] = []
    for shard in shards:
        for wp in shard["writePaths"]:
            entries.append((wp.rstrip("/"), shard["scope"]))
    entries.sort(key=lambda item: item[0])
    for i in range(len(entries)):
        p1, s1 = entries[i]
        for j in range(i + 1, len(entries)):
            p2, s2 = entries[j]
            if s1 == s2:
                continue
            if p2 == p1 or p2.startswith(p1 + "/"):
                raise ValueError(
                    f"Overlapping Phase 2 write scopes detected: "
                    f"{s1} ({p1}) overlaps {s2} ({p2})"
                )


def plan_phase2_shards(
    phase1_results: list[dict[str, Any]],
    shard_meta_by_scope: dict[str, dict[str, Any]],
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    """Convert Phase 1 findings into strictly disjoint Phase 2 migration shards."""
    grouped: dict[str, dict[str, Any]] = {}
    deferred_global: list[dict[str, Any]] = []

    for finding in phase1_results:
        scope = finding["scope"]
        coupled = [f.replace("\\", "/").lstrip("./") for f in finding.get("coupledFiles", []) if f.strip()]
        if not coupled:
            continue

        meta = shard_meta_by_scope.get(scope, {})
        kind = meta.get("kind", "leaf")

        if scope in NON_MIGRATABLE_SHARDS or kind == "wiring":
            deferred_global.append(finding)
            continue

        if kind == "sweep":
            for file_path in coupled:
                if _is_forbidden_global_file(file_path):
                    deferred_global.append(
                        {
                            "scope": scope,
                            "coupledFiles": [file_path],
                            "spiEdges": finding.get("spiEdges", []),
                            "riskNotes": f"Deferred global convergence file from sweep: {file_path}",
                        }
                    )
                    continue
                tight = _derive_write_scope_for_file(file_path)
                if not tight:
                    continue
                bucket = grouped.setdefault(
                    tight,
                    {
                        "scope": tight,
                        "writePaths": [tight],
                        "workspace": _infer_workspace(tight),
                        "coupledFiles": [],
                        "spiEdges": list(finding.get("spiEdges", [])),
                        "riskNotes": finding.get("riskNotes", ""),
                    },
                )
                if file_path not in bucket["coupledFiles"]:
                    bucket["coupledFiles"].append(file_path)
            continue

        writable_files = []
        for file_path in coupled:
            if _is_forbidden_global_file(file_path):
                deferred_global.append(
                    {
                        "scope": scope,
                        "coupledFiles": [file_path],
                        "spiEdges": finding.get("spiEdges", []),
                        "riskNotes": f"Deferred global convergence file from {scope}: {file_path}",
                    }
                )
            else:
                writable_files.append(file_path)

        if not writable_files:
            continue

        write_paths = list(meta.get("paths") or [scope])
        bucket = grouped.setdefault(
            scope,
            {
                "scope": scope,
                "writePaths": write_paths,
                "workspace": _infer_workspace(scope),
                "coupledFiles": [],
                "spiEdges": [],
                "riskNotes": "",
            },
        )
        for fp in writable_files:
            if fp not in bucket["coupledFiles"]:
                bucket["coupledFiles"].append(fp)
        for edge in finding.get("spiEdges", []):
            if edge not in bucket["spiEdges"]:
                bucket["spiEdges"].append(edge)
        if finding.get("riskNotes"):
            bucket["riskNotes"] = (
                (bucket["riskNotes"] + "\n" + finding["riskNotes"]).strip()
                if bucket["riskNotes"]
                else finding["riskNotes"]
            )

    planned = [grouped[k] for k in sorted(grouped)]
    assert_disjoint_write_scopes(planned)
    return planned, deferred_global


def _to_wsl_path(win_or_posix: pathlib.Path) -> str:
    raw = str(win_or_posix)
    if len(raw) >= 2 and raw[1] == ":":
        drive = raw[0].lower()
        rest = raw[2:].replace("\\", "/")
        return f"/mnt/{drive}{rest}"
    return raw.replace("\\", "/")


def _local_test_hint(shard: dict[str, Any], repo_root: pathlib.Path) -> str:
    ws = shard["workspace"]
    scope = shard["scope"]
    main_wsl = _to_wsl_path(repo_root)
    if ws == "backend":
        rel = scope.removeprefix("backend/")
        return (
            f"Run in Linux/WSL or Go Linux container (never run `go` natively on Windows or run `extcatalog generate`):\n"
            f"   Linux/WSL under `backend/`: `./tools/go --fast test -count=1 ./{rel}/...`\n"
            f"   Or via Linux Docker container reusing cached modules (`{main_wsl}/backend/.cache/modules:/go/pkg/mod:ro`, `GOWORK=off`, `CGO_ENABLED=0`)."
        )
    if ws == "web":
        return (
            f"Run in Linux/WSL or Node Linux container (never run `pnpm`/`vitest` natively on Windows or run `pnpm install`):\n"
            f"   Linux/WSL under `web/`: `./node_modules/.bin/tsc --noEmit && ./node_modules/.bin/vitest run <matching-tests-under-{scope}>`\n"
            f"   If running in an isolated branch container, bind-mount `{main_wsl}/web/node_modules:/workspace/web/node_modules:ro`."
        )
    if ws == "desktop-win":
        if scope.startswith("desktop-win/frontend"):
            return "Run in Linux container under `desktop-win/frontend/`: lint & vitest."
        return "Run under `desktop-win/`: `CGO_ENABLED=0 go test -count=1 ./internal/...`."
    return "Run the smallest scoped unit test covering only this shard."


def validate_branch_boundaries(
    shard: dict[str, Any],
    changed_files: list[str],
) -> list[dict[str, str]]:
    """Deterministic Python guard checking Phase 2 branch edits against writeScope."""
    violations: list[dict[str, str]] = []
    allowed = shard["writePaths"]
    for raw_path in changed_files:
        clean = raw_path.replace("\\", "/").lstrip("./")
        if not clean:
            continue
        global_err = _is_forbidden_global_file(clean)
        if global_err:
            violations.append(
                {
                    "scope": shard["scope"],
                    "file": clean,
                    "reason": global_err,
                }
            )
            continue
        if not _path_within_scope(clean, allowed):
            violations.append(
                {
                    "scope": shard["scope"],
                    "file": clean,
                    "reason": f"Out-of-bounds edit outside assigned writePaths {allowed}",
                }
            )
    return violations


# ---------------------------------------------------------------------------
# Prompt Builders
# ---------------------------------------------------------------------------


def build_phase1_prompt(shard: dict[str, Any]) -> str:
    paths_bullet = "\n".join(f"  - `{p}`" for p in shard["paths"])
    return f"""Audit Kanri scope `{shard["scope"]}` (read-only reconnaissance).

Assigned paths (inspect ONLY files under these paths):
{paths_bullet}

Target coupling patterns to identify:
1. Legacy `domains/library/locks` collaborative-lock contracts & SPI/HTTP consumers:
   - Manifest/Go SPI references: `domains/library/locks`, `domains.locks`, `locks.checker`, `locks.store`, `locks.coordinator`, `library.collab` runtimecfg schema, `domains.locks.worker`, `accounts.cleanup` (`locks`), `kb_collab_docs` / `kb_collab_updates`, legacy collab errors (`ErrRoomFull`, `ErrInvalidTicket`, `ErrLockConflict`), or cross-leaf narrow ports (`CheckWriteAllowed`, `CheckWriteAllowedBatch`, `AcquireNodeLock`, `RenewNodeLock`, `ReleaseNodeLock`, `LockCheckResult`, `LockLease`).
   - HTTP routes & client callers: `/api/v1/spaces/{{spaceId}}/locks`, `/api/v1/spaces/{{spaceId}}/nodes/{{nodeId}}/lock`, `/api/v1/admin/locks`, or client lock stores/hooks/sync guards interacting with collaborative editing.
   - Note in `riskNotes` whether each hit is (a) stale legacy collab debt attached to `domains/library/locks` OR (b) an active binary/checkout lock contract that must remain compatible during migration.
2. Bare `Y.Text("codemirror")` CRDT contract coupling:
   - Direct `ydoc.getText("codemirror")`, `Y.Text("codemirror")`, `y-codemirror.next`, `yCollab`, or hardcoded `"codemirror"` shared-type assumptions in `web/`, `backend/extensions/domains/collab/engine`, or `desktop-win/`.
   - Gaps where Cloud Docs / Markdown / visual editors or backend materializers bypass mode-aware `domains/collab/engine` multi-modal CRDT contracts (`Y.XmlFragment("blocks")` + `Y.Map("pageMeta")` for `page`, `canvas`, `sheets`, explicit `codemirror` for code) or send unvalidated client snapshots instead of server-authoritative `SyncStep1 -> SyncStep2`.

Strict hygiene rules:
- Report ONLY repository-relative forward-slash paths inside your assigned paths in `coupledFiles`.
- Exclude false positives: Go `sync.Mutex`/`RWMutex`, SQLite WAL locks, `pnpm-lock.yaml`, auth account lockouts, or purely decorative UI padlock icons unrelated to document checkout locks or collab editing.
- Format each entry in `spiEdges` as `"<source> -> <target>: <contract/route/crdt-type>"`.
- Always finish via the `finish` tool matching the required JSON schema (`scope` MUST equal `{shard["scope"]}`). If no coupling exists, return empty `coupledFiles` and `spiEdges` and summarize what was checked in `riskNotes`.
"""


def build_phase2_prompt(
    shard: dict[str, Any],
    migration_goal: str,
    repo_root: pathlib.Path,
    extra_instruction: str = "",
) -> str:
    allowed_bullet = "\n".join(f"  - `{p}`" for p in shard["writePaths"])
    coupled_bullet = "\n".join(f"  - `{f}`" for f in shard["coupledFiles"]) or "  - (none)"
    edges_bullet = "\n".join(f"  - {e}" for e in shard["spiEdges"]) or "  - (none)"
    forbidden_bullet = "\n".join(
        f"  - `{p}`"
        for p in (
            "backend/extensions/catalog/*/catalog_gen.go",
            "backend/extensions/catalog/*/openapi.generated.json",
            "backend/extensions/catalog/*/profile.json",
            "backend/extensions/assemble/*",
            "backend/docs/specs/surface-lock.json",
            "backend/go.mod / backend/go.sum",
            "web/src/lib/api/generated.d.ts",
            "console/src/lib/api-generated.d.ts",
        )
    )
    shard_specific_block = (
        f"\nShard-specific migration instructions:\n{extra_instruction.strip()}\n"
        if extra_instruction.strip()
        else ""
    )
    return f"""Execute isolated Phase 2 shard migration for `{shard["scope"]}`.

Migration objective:
{migration_goal}
{shard_specific_block}
Phase 1 findings for this shard:
- Coupled files:
{coupled_bullet}
- SPI / CRDT edges:
{edges_bullet}
- Risk notes:
{shard["riskNotes"]}

MANDATORY BOUNDARY RULES (kanri-domain-fanout Mode A + Mode B):
1. Exclusive write scope — you may ONLY modify or create files inside:
{allowed_bullet}
   Never edit files outside these paths.
2. Strictly forbidden global convergence files — NEVER modify or regenerate:
{forbidden_bullet}
   Do NOT run `extcatalog generate`, `surfacecheck` regeneration, or repo-wide formatters.
3. Scoped verification — run ONLY local fast tests for this shard:
   {_local_test_hint(shard, repo_root)}
   If this shard is blocked by an upstream shared contract change (Phase 0 single-writer dependency) or missing runtime environment, set `status: "blocked"`, explain the exact file/line blocker in `blocker`, and do NOT guess or bypass boundaries.

Return your structured handoff strictly matching the JSON schema:
- `status`: `"complete"` | `"continue"` | `"blocked"`
- `summary`: precise list of modified modules/files and semantic changes
- `evidence`: exact test command(s), pass/fail counts, and `git diff --stat`
- `nextSteps`: remaining follow-up modules/tasks (`[]` when `"complete"`)
- `blocker`: concrete blocker with file:line (`""` when not blocked)
"""


def build_phase2_diff_prompt(scope: str) -> str:
    return (
        f"Before this ephemeral branch workspace for `{scope}` is cleaned up, "
        f"run `git status --porcelain`, `git diff --name-only`, `git diff --stat`, "
        f"and `git diff` (including any newly added untracked files via `git diff --no-index` "
        f"or `git add -N` + `git diff`) and return the exact `changedFiles`, `diffStat`, "
        f"and `unifiedDiff` via `finish`."
    )


def build_phase3_prompt(
    phase1_results: list[dict[str, Any]],
    deferred_global: list[dict[str, Any]],
    phase2_records: list[dict[str, Any]],
) -> str:
    payload = {
        "phase1CoupledScopes": [r for r in phase1_results if r.get("coupledFiles")],
        "deferredGlobalConvergenceScopes": deferred_global,
        "phase2ShardResults": [
            {
                "scope": rec["scope"],
                "writePaths": rec["writePaths"],
                "handoff": rec["handoff"],
                "changedFiles": rec["changedFiles"],
                "diffStat": rec["diffStat"],
                "patchFile": rec["patchFile"],
                "deterministicBoundaryViolations": rec["deterministicBoundaryViolations"],
            }
            for rec in phase2_records
        ],
    }
    serialized = json.dumps(payload, ensure_ascii=False, indent=2)
    return f"""Act as the independent Phase 3 Convergence Verifier (Trust-but-Verify protocol).

You are reviewing isolated Phase 2 migration branch results against the live repository
and the Phase 1 coupling topology. Do NOT modify repository files.

Input report from Phase 1 and Phase 2:
```json
{serialized}
```

Verification duties:
1. Boundary audit (`boundaryViolations`):
   - Inspect every shard's `changedFiles`, `diffStat`, `patchFile` (if present on disk), and `deterministicBoundaryViolations`.
   - Flag any edit outside its assigned `writePaths` or any touch to global convergence files (`catalog_gen.go`, `surface-lock.json`, `openapi.generated.json`, `profile.json`, `backend/go.mod`, `backend/extensions/assemble/*`, `web/src/lib/api/generated.d.ts`).
2. Handoff contract hygiene (`handoffIssues`):
   - Verify `complete` shards include real local test evidence and empty `nextSteps`.
   - Verify `continue` shards declare concrete `nextSteps`.
   - Verify `blocked` shards declare concrete `blocker` diagnostics.
3. Topological merge order (`mergeOrder`):
   - Inspect relevant `extension.json` files and Phase 1 `spiEdges` in the live repo as needed to produce the exact ordered merge sequence:
     - Phase 0 / shared contracts & SPI providers (`domains/library/locks`, `domains/collab/engine`, `contracts/`)
     - Backend domain consumers (`domains/library/spaces`, `domains/site/runtimeconfig`, etc.)
     - Single-writer global convergence (`./tools/go run ./tools/extcatalog generate -profile serverfull`, OpenAPI & `surface-lock.json` sync)
     - Client consumers (`web/`, `desktop-win/`, `console/` if applicable)
4. Complete `make gate-auto` & cross-workspace verification checklist (`gateAutoChecklist`):
   - Include exact, live Kanri commands (Linux/WSL for `backend/` and `web/`; Windows native for `desktop-win/` Go engine):
     - `backend/`: `./tools/go run ./tools/extcatalog generate -profile serverfull`, `make arch-static`, `./tools/go --fast run ./tools/testgate -tier=auto -plan-only`, `make gate-auto`, `make surface-check`, `make doccheck`
     - `web/`: `pnpm run api:check`, `pnpm run site-config:check`, `pnpm run lint`, `pnpm run test`, `pnpm run build`
     - `desktop-win/`: `cd desktop-win/frontend && pnpm run lint && pnpm run test && pnpm run build`, and Windows native `cd desktop-win && CGO_ENABLED=0 go test -count=1 ./...`
5. Set `verdict`:
   - `"pass"` if zero boundary violations, zero blocked shards, and all handoffs valid;
   - `"blocked"` if any shard is blocked;
   - `"needs_fix"` otherwise.
"""


# ---------------------------------------------------------------------------
# Phase Runners
# ---------------------------------------------------------------------------


async def _run_phase1_shard(shard: dict[str, Any], model: str) -> dict[str, Any]:
    prompt = build_phase1_prompt(shard)
    role = f"P1 Audit: {shard['scope']}"
    last_err: Exception | None = None
    for attempt in range(2):
        try:
            result = await agent(
                prompt,
                schema=PHASE1_SCHEMA,
                role=role if attempt == 0 else f"{role} (retry)",
                type_name="research",
                workspace="inherit",
                model=model,
            )
            result["scope"] = shard["scope"]
            return result
        except BudgetExceeded:
            raise
        except Exception as exc:
            last_err = exc
            log(f"[Phase 1] shard {shard['scope']} attempt {attempt + 1} failed: {exc}")
    raise RuntimeError(f"Phase 1 shard {shard['scope']} failed after retry: {last_err}")


async def _run_phase2_shard(
    shard: dict[str, Any],
    migration_goal: str,
    repo_root: pathlib.Path,
    extra_instruction: str,
    model: str,
    export_patches: bool,
    patch_dir: pathlib.Path,
) -> dict[str, Any]:
    worker = agent(
        role=f"P2 Migrate: {shard['scope']}",
        type_name="self",
        workspace="branch",
        model=model,
    )
    changed_files: list[str] = []
    diff_stat = ""
    patch_file = ""
    try:
        handoff = await worker(
            build_phase2_prompt(shard, migration_goal, repo_root, extra_instruction),
            schema=PHASE2_HANDOFF_SCHEMA,
        )
        if export_patches and handoff.get("status") != "blocked":
            captured = await worker(
                build_phase2_diff_prompt(shard["scope"]),
                schema=PHASE2_DIFF_CAPTURE_SCHEMA,
            )
            changed_files = [
                f.replace("\\", "/").lstrip("./")
                for f in captured.get("changedFiles", [])
                if f.strip()
            ]
            diff_stat = captured.get("diffStat", "")
            unified_diff = captured.get("unifiedDiff", "")
            if unified_diff.strip():
                patch_dir.mkdir(parents=True, exist_ok=True)
                safe_name = re.sub(r"[^a-zA-Z0-9._-]+", "_", shard["scope"]).strip("_")
                target_patch = patch_dir / f"{safe_name}.patch"
                normalized_diff = unified_diff.replace("\r\n", "\n")
                if not normalized_diff.endswith("\n"):
                    normalized_diff += "\n"
                target_patch.write_text(normalized_diff, encoding="utf-8", newline="\n")
                patch_file = target_patch.as_posix()
    finally:
        del worker

    violations = validate_branch_boundaries(shard, changed_files)
    return {
        "scope": shard["scope"],
        "writePaths": shard["writePaths"],
        "workspace": shard["workspace"],
        "handoff": handoff,
        "changedFiles": changed_files,
        "diffStat": diff_stat,
        "patchFile": patch_file,
        "deterministicBoundaryViolations": violations,
    }


def _load_phase1_report(repo_root: pathlib.Path, report_path: str) -> list[dict[str, Any]]:
    target = pathlib.Path(report_path)
    if not target.is_absolute():
        target = repo_root / target
    raw = json.loads(target.read_text(encoding="utf-8"))
    if isinstance(raw, list):
        return raw
    if isinstance(raw, dict):
        p1 = raw.get("phase1")
        if isinstance(p1, dict):
            findings = list(p1.get("coupledFindings") or [])
            for clean_scope in p1.get("cleanScopes") or []:
                findings.append(
                    {
                        "scope": clean_scope,
                        "coupledFiles": [],
                        "spiEdges": [],
                        "riskNotes": "Loaded from prior Phase 1 report (clean).",
                    }
                )
            return findings
    raise ValueError(f"Unsupported phase1_report_path format: {target}")


def _summarize_phase1_topology(
    phase1_results: list[dict[str, Any]],
    shard_meta_by_scope: dict[str, dict[str, Any]],
) -> dict[str, Any]:
    coupled_scopes = [r for r in phase1_results if r.get("coupledFiles")]
    clean_scopes = [r["scope"] for r in phase1_results if not r.get("coupledFiles")]
    all_edges: list[str] = []
    for r in coupled_scopes:
        for edge in r.get("spiEdges", []):
            if edge not in all_edges:
                all_edges.append(edge)

    planned_p2, deferred_global = plan_phase2_shards(phase1_results, shard_meta_by_scope)
    return {
        "totalScopesAudited": len(phase1_results),
        "coupledScopeCount": len(coupled_scopes),
        "cleanScopeCount": len(clean_scopes),
        "totalCoupledFiles": sum(len(r.get("coupledFiles", [])) for r in coupled_scopes),
        "uniqueSpiEdgeCount": len(all_edges),
        "coupledFindings": coupled_scopes,
        "cleanScopes": clean_scopes,
        "spiEdges": all_edges,
        "proposedPhase2WriteScopes": [
            {
                "scope": s["scope"],
                "writePaths": s["writePaths"],
                "workspace": s["workspace"],
                "coupledFileCount": len(s["coupledFiles"]),
            }
            for s in planned_p2
        ],
        "deferredGlobalConvergence": [
            {
                "scope": g["scope"],
                "coupledFiles": g.get("coupledFiles", []),
                "riskNotes": g.get("riskNotes", ""),
            }
            for g in deferred_global
        ],
    }


# ---------------------------------------------------------------------------
# Workflow Entrypoint
# ---------------------------------------------------------------------------


async def main() -> None:
    cfg = args if isinstance(globals().get("args"), dict) else {}
    repo_root = pathlib.Path(WORKSPACES[0]) if WORKSPACES else pathlib.Path.cwd()

    stop_after_phase = int(cfg.get("stop_after_phase", 3))
    shard_mode = str(cfg.get("shard_mode", "adaptive"))
    explicit_scopes = cfg.get("scopes")
    phase1_report_path = cfg.get("phase1_report_path")
    phase2_scopes_arg = cfg.get("phase2_scopes")
    prior_phase2_records_path = cfg.get("prior_phase2_records_path")
    shard_instructions = cfg.get("shard_instructions") or {}
    migration_goal = str(cfg.get("migration_goal", DEFAULT_MIGRATION_GOAL))

    phase1_model = str(cfg.get("phase1_model", "flash"))
    phase2_model = str(cfg.get("phase2_model", "inherit"))
    phase3_model = str(cfg.get("phase3_model", "inherit"))

    phase1_concurrency = int(cfg.get("phase1_concurrency", 7))
    phase2_concurrency = int(cfg.get("phase2_concurrency", 4))
    export_patches = bool(cfg.get("export_patches", True))
    report_path_arg = cfg.get("report_path")

    p1_budget = cfg.get("phase1_budget") or {}
    p2_budget = cfg.get("phase2_budget") or {}
    p3_budget = cfg.get("phase3_budget") or {}

    shards = discover_phase1_shards(
        repo_root=repo_root,
        shard_mode=shard_mode,
        explicit_scopes=explicit_scopes,
    )
    shard_meta_by_scope = {s["scope"]: s for s in shards}

    # -------------------- Phase 1: Parallel Read-Only Audit --------------------
    phase("Phase 1: Parallel Read-Only Audit")
    if phase1_report_path:
        phase1_results = _load_phase1_report(repo_root, str(phase1_report_path))
        log(
            f"[Phase 1] loaded {len(phase1_results)} prior finding(s) from "
            f"{phase1_report_path} (skipping redundant read-only scan)."
        )
    else:
        log(
            f"Discovered {len(shards)} Phase 1 shard(s) (mode={shard_mode}, "
            f"model={phase1_model}, concurrency={phase1_concurrency})."
        )

        async def run_phase1(budget_scope: Any) -> list[dict[str, Any]]:
            batches = _chunked(shards, phase1_concurrency)
            batched_results = await pipeline(
                batches,
                lambda batch: parallel(
                    batch,
                    lambda shard: _run_phase1_shard(shard, phase1_model),
                ),
            )
            flat: list[dict[str, Any]] = []
            for group in batched_results:
                flat.extend(group)
            usage = tokens_used(budget_scope)
            log(
                f"[Phase 1] completed {len(flat)} shard(s); "
                f"tokens={usage['total_tokens']} (in={usage['input_tokens']}, "
                f"out={usage['output_tokens']}, cache={usage['cache_read_tokens']})."
            )
            return flat

        phase1_results = await with_budget(
            run_phase1,
            max_tokens=int(p1_budget.get("max_tokens", 15_000_000)),
            max_agents=int(p1_budget.get("max_agents", max(len(shards) * 2, 10))),
            max_seconds=int(p1_budget.get("max_seconds", 900)),
        )

    topology_summary = _summarize_phase1_topology(phase1_results, shard_meta_by_scope)
    report: dict[str, Any] = {
        "workflow": "kanri-domain-fanout-audit-and-migrate",
        "conversationId": CONVERSATION_ID,
        "stopAfterPhase": stop_after_phase,
        "shardMode": shard_mode,
        "phase1": topology_summary,
        "phase2": None,
        "phase3": None,
    }

    if stop_after_phase <= 1:
        log(
            f"Stopping after Phase 1 as requested: "
            f"{topology_summary['coupledScopeCount']}/{topology_summary['totalScopesAudited']} "
            f"scopes coupled, {topology_summary['totalCoupledFiles']} files, "
            f"{topology_summary['uniqueSpiEdgeCount']} SPI/CRDT edges."
        )
        _emit_report(repo_root, report, report_path_arg)
        return

    # ---------------- Phase 2: Isolated Disjoint-Scope Migration ---------------
    phase("Phase 2: Isolated Disjoint-Scope Migration")
    planned_p2, deferred_global = plan_phase2_shards(phase1_results, shard_meta_by_scope)
    skipped_preserve_scopes: list[str] = []
    if phase2_scopes_arg:
        allow_set = {s.strip().strip("/").replace("\\", "/") for s in phase2_scopes_arg if s.strip()}
        filtered_p2 = []
        for shard in planned_p2:
            if shard["scope"] in allow_set:
                filtered_p2.append(shard)
            else:
                skipped_preserve_scopes.append(shard["scope"])
        planned_p2 = filtered_p2

    resumed_records: list[dict[str, Any]] = []
    resumed_scopes: set[str] = set()
    if prior_phase2_records_path:
        prior_path = pathlib.Path(str(prior_phase2_records_path))
        if not prior_path.is_absolute():
            prior_path = repo_root / prior_path
        loaded_prior = json.loads(prior_path.read_text(encoding="utf-8"))
        if not isinstance(loaded_prior, list):
            raise ValueError(f"prior_phase2_records_path must contain a JSON list: {prior_path}")
        for rec in loaded_prior:
            scope_key = str(rec["scope"])
            write_paths = list(rec.get("writePaths") or [scope_key])
            rec["deterministicBoundaryViolations"] = validate_branch_boundaries(
                {"scope": scope_key, "writePaths": write_paths},
                list(rec.get("changedFiles") or []),
            )
            resumed_records.append(rec)
            resumed_scopes.add(scope_key)
        planned_p2 = [s for s in planned_p2 if s["scope"] not in resumed_scopes]

    log(
        f"Planned {len(planned_p2)} pending disjoint Phase 2 write shard(s); "
        f"reused {len(resumed_records)} prior completed shard(s); "
        f"skipped {len(skipped_preserve_scopes)} preserve-only scope(s); "
        f"deferred {len(deferred_global)} global convergence item(s) to Phase 3."
    )

    patch_dir = repo_root / ".agents" / "scratch" / f"fanout-{CONVERSATION_ID}" / "patches"

    async def run_phase2(budget_scope: Any) -> list[dict[str, Any]]:
        if not planned_p2:
            return []
        batches = _chunked(planned_p2, phase2_concurrency)
        batched = await pipeline(
            batches,
            lambda batch: parallel(
                batch,
                lambda shard: _run_phase2_shard(
                    shard=shard,
                    migration_goal=migration_goal,
                    repo_root=repo_root,
                    extra_instruction=str(shard_instructions.get(shard["scope"], "")),
                    model=phase2_model,
                    export_patches=export_patches,
                    patch_dir=patch_dir,
                ),
            ),
        )
        flat: list[dict[str, Any]] = []
        for group in batched:
            flat.extend(group)
        usage = tokens_used(budget_scope)
        log(
            f"[Phase 2] completed {len(flat)} isolated branch shard(s); "
            f"tokens={usage['total_tokens']}."
        )
        return flat

    new_phase2_records = await with_budget(
        run_phase2,
        max_tokens=int(p2_budget.get("max_tokens", 80_000_000)),
        max_agents=int(p2_budget.get("max_agents", max(len(planned_p2) * 2 + 2, 10))),
        max_seconds=int(p2_budget.get("max_seconds", 2400)),
    )
    phase2_records = sorted(
        resumed_records + new_phase2_records,
        key=lambda rec: rec["scope"],
    )

    report["phase2"] = {
        "disjointShardCount": len(phase2_records),
        "skippedPreserveScopes": skipped_preserve_scopes,
        "records": phase2_records,
    }

    if stop_after_phase <= 2:
        log("Stopping after Phase 2 as requested.")
        _emit_report(repo_root, report, report_path_arg)
        return

    # --------------- Phase 3: Independent Convergence Verifier -----------------
    phase("Phase 3: Independent Convergence Verification")

    async def run_phase3(budget_scope: Any) -> dict[str, Any]:
        verdict = await agent(
            build_phase3_prompt(phase1_results, deferred_global, phase2_records),
            schema=PHASE3_VERIFY_SCHEMA,
            role="P3 Convergence Verifier",
            type_name="research",
            workspace="inherit",
            model=phase3_model,
        )
        usage = tokens_used(budget_scope)
        log(
            f"[Phase 3] verifier verdict={verdict['verdict']}; "
            f"boundaryViolations={len(verdict['boundaryViolations'])}; "
            f"tokens={usage['total_tokens']}."
        )
        return verdict

    phase3_result = await with_budget(
        run_phase3,
        max_tokens=int(p3_budget.get("max_tokens", 3_000_000)),
        max_agents=int(p3_budget.get("max_agents", 2)),
        max_seconds=int(p3_budget.get("max_seconds", 600)),
    )

    report["phase3"] = phase3_result
    _emit_report(repo_root, report, report_path_arg)


def _emit_report(
    repo_root: pathlib.Path,
    report: dict[str, Any],
    report_path_arg: str | None,
) -> None:
    report["totalTokens"] = tokens_used()
    serialized = json.dumps(report, ensure_ascii=False, indent=2)
    if report_path_arg:
        target = pathlib.Path(report_path_arg)
        if not target.is_absolute():
            target = repo_root / target
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(serialized + "\n", encoding="utf-8")
        log(f"Saved workflow report to {target.as_posix()}")
    print(serialized)


await main()
