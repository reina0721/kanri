import {execFileSync} from 'node:child_process';

// Offline Git tree reader used to verify same-repository commit permalinks
// even after historical directories have been retired from the working tree.
export function openEvidence(root, revision) {
  const git = args => execFileSync('git', args, {cwd: root, encoding: 'utf8', maxBuffer: 32 * 1024 * 1024});
  const entries = new Map();
  const folded = new Set();
  for (const row of git(['ls-tree', '-rz', '-t', '--full-tree', revision]).split('\0')) {
    if (!row) continue;
    const tab = row.indexOf('\t');
    const [mode, kind, object] = row.slice(0, tab).split(' ');
    const name = row.slice(tab + 1);
    entries.set(name, {mode, kind, object});
    folded.add(name.toLowerCase());
  }
  const blobs = new Map();
  return {
    revision,
    status(name) {
      if (name === '') return null;
      let current = '';
      for (const part of name.split('/')) {
        current = current ? current + '/' + part : part;
        const item = entries.get(current);
        if (!item) return folded.has(current.toLowerCase()) ? 'path-case-mismatch' : 'missing-target';
        if (item.mode === '120000' || item.kind === 'commit') return 'unverified-archive-target';
      }
      return null;
    },
    directory(name) { return name === '' || entries.get(name)?.kind === 'tree'; },
    file(name) { return entries.get(name)?.kind === 'blob' && entries.get(name).mode !== '120000'; },
    read(name) {
      const {object} = entries.get(name);
      if (!blobs.has(object)) blobs.set(object, git(['cat-file', 'blob', object]));
      return blobs.get(object);
    }
  };
}
