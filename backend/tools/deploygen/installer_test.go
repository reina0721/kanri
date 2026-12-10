package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestDocumentedDeployments(t *testing.T) {
	root := filepath.Join("..", "..", "..", "deploy")
	docs, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	options := regexp.MustCompile(`[ \t]+\[([a-z-]+)\]=`)
	for _, app := range []string{"backend", "console", "web"} {
		script, err := os.ReadFile(filepath.Join(root, app, "deploy.sh"))
		if err != nil {
			t.Fatal(err)
		}
		cmd := regexp.MustCompile("(?m)^set -o pipefail && curl [^\\n]+/deploy/" + app + "/deploy.sh [^\\n]+(?:\\n  --[^\\n]+)+")
		examples := cmd.FindAllString(string(docs), -1)
		if len(examples) != 2 {
			t.Fatalf("%s has %d deployment examples", app, len(examples))
		}
		for _, match := range options.FindAllStringSubmatch(string(script), -1) {
			key := match[1]
			if key == "" {
				continue
			}
			for _, line := range examples {
				if strings.Count(line, "--"+key+" ") != 1 {
					t.Errorf("%s: missing or duplicate --%s in deployment command", app, key)
				}
			}
		}
	}
}

// All external operations run against shell functions, including failure paths.
const fixture = `
docker() {
  printf 'docker %s\n' "$*" >&2
  case "$1" in
    version) echo linux/amd64 ;;
    container)
      if [[ $* == *Labels* ]]; then echo "example/kanri/$app"; else echo old123; fi ;;
    build)
      while [[ $1 != --iidfile ]]; do shift; done
      cat >/dev/null; echo sha256:mock >"$2" ;;
    create) echo new456 ;;
    inspect)
      if [[ $* == *Running* ]]; then echo true
      elif [[ $* == *Name* ]]; then echo /custom.kanri-old-old123
      else echo exited; fi ;;
    network|rename|start|stop|rm|image) ;;
    *) return 1 ;;
  esac
}
curl() {
  case "$*" in
    *SHA256SUMS*)
      { printf mock | sha256sum | awk -v file="$app.Dockerfile" '{print $1"  "file}'
        printf archive | sha256sum | awk -v file="$asset" '{print $1"  "file}'
      } >"${!#}" ;;
    *Dockerfile*) printf mock >"${!#}" ;;
    *) [[ $kind != rollback ]] || return 1
       echo '<meta name="kanri-web-url"><meta name="kanri-console-url">' ;;
  esac
}
app=$1; kind=$2; shift 2
asset="kanri-$app.tar.gz"
if [[ $app == backend ]]; then asset=bundle-linux-amd64.tar.gz; fi
source ./deploy.sh --repo example/kanri --container-name custom --version=v0.1.0-rc.1 \
  --network isolated --host-port 4141 --listen-port=4242 --image sample "$@"
`

func TestDeploymentTransaction(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if runtime.GOOS == "windows" {
		bash = filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
	} else if err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"backend", "console", "web"} {
		for _, kind := range []string{"success", "rollback", "invalid"} {
			t.Run(app+"/"+kind, func(t *testing.T) {
				args := []string{"-c", fixture, "fixture", app, kind}
				if kind == "invalid" {
					args = append(args, "--version", "stable")
				}
				if app == "backend" {
					args = append(args, "--set", "AUTH_SESSION_VALIDATION_MODE=coherent")
				} else {
					args = append(args, "--api-target", "https://api.example.test:9300")
				}
				cmd := exec.CommandContext(t.Context(), bash, args...)
				cmd.Dir = filepath.Join("..", "..", "..", "deploy", app)
				out, err := cmd.CombinedOutput()
				log := string(out)
				if kind == "invalid" {
					if err == nil || !strings.Contains(log, "duplicate --version") || strings.Contains(log, "docker version") {
						t.Fatal(log)
					}
					return
				}
				for _, part := range []string{"--no-cache", "--network isolated", "127.0.0.1:4141:4242", "docker stop -t 35 old123", "docker rename new456 custom"} {
					if !strings.Contains(log, part) {
						t.Fatalf("missing %q: %s", part, log)
					}
				}
				if kind == "success" {
					if err != nil || !strings.Contains(log, "docker image tag sha256:mock sample:v0.1.0-rc.1") || !strings.Contains(log, "docker rm old123") {
						t.Fatal(log)
					}
				} else if err == nil || !strings.Contains(log, "docker rm -f new456") || !strings.Contains(log, "docker rename old123 custom") || !strings.Contains(log, "docker start old123") || strings.Contains(log, "docker rm old123") {
					t.Fatal(log)
				}
			})
		}
	}
}
