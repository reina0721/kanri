// Command deploygen renders standalone Release installers from the shared deployment contract.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

//go:embed *.tmpl
var templates embed.FS

type component struct {
	Name, Peer, Port, ListenPort, Keys, BinaryPrefix string
	Backend, Installer                               bool
}

func render(root string) (map[string][]byte, error) {
	raw, err := os.ReadFile(filepath.Join(root, "backend/docs/specs/surface-lock.json"))
	if err != nil {
		return nil, err
	}
	var contract struct{ ConfigUnits []struct{ Keys []string } }
	if err = json.Unmarshal(raw, &contract); err != nil {
		return nil, err
	}
	keys := []string{
		"DATABASE_MODE", "DATABASE_URI", "DATABASE_NAME", "DATABASE_EMBEDDED_PATH",
		"DATABASE_USERNAME", "DATABASE_PASSWORD", "DATABASE_TLS_CA_BASE64", "DATABASE_TLS_CERT_BASE64", "DATABASE_TLS_KEY_BASE64",
		"KANRI_TOPOLOGY_LOCKED", "KANRI_TOPOLOGY_LOCAL_KEYS", "KANRI_STORE_*",
	}
	for _, unit := range contract.ConfigUnits {
		keys = append(keys, unit.Keys...)
	}
	slices.Sort(keys)
	joinedKeys := strings.Join(slices.Compact(keys), "|")
	apps := []component{
		{Name: "backend", Port: "30000", ListenPort: "30000", Backend: true, Installer: true, BinaryPrefix: "kanri", Keys: joinedKeys},
		{Name: "realtime-gateway", Port: "30001", ListenPort: "30001", Backend: true, BinaryPrefix: "kanri-realtime-gateway", Keys: joinedKeys},
		{Name: "async-worker", Port: "30002", ListenPort: "30002", Backend: true, BinaryPrefix: "kanri-async-worker", Keys: joinedKeys},
		{Name: "data-maintenance", Port: "30003", ListenPort: "30003", Backend: true, BinaryPrefix: "kanri-data-maintenance", Keys: joinedKeys},
		{Name: "system-updater", Port: "30004", ListenPort: "30004", Backend: true, BinaryPrefix: "kanri-system-updater", Keys: joinedKeys},
		{Name: "console", Peer: "web", Port: "5174", ListenPort: "8080", Installer: true},
		{Name: "web", Peer: "console", Port: "5173", ListenPort: "8080", Installer: true},
	}
	t, err := template.New("deploy").Delims("<%", "%>").ParseFS(templates, "*.tmpl")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, app := range apps {
		templatesToRender := []string{"Dockerfile"}
		if app.Installer {
			templatesToRender = append(templatesToRender, "deploy.sh")
		}
		for _, name := range templatesToRender {
			var buf bytes.Buffer
			if err = t.ExecuteTemplate(&buf, name+".tmpl", app); err != nil {
				return nil, err
			}
			files[filepath.Join(root, "deploy", app.Name, name)] = buf.Bytes()
		}
	}
	return files, nil
}

func main() {
	files, err := render("..")
	if err == nil {
		for path, data := range files {
			if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				break
			}
			if err = os.WriteFile(path, data, 0755); err != nil {
				break
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
