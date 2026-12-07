// Package testcheckout stages the inputs of independent product and SDK tests.
package testcheckout

import (
	"net/url"
	"os"
	"strings"
)

// RuntimeEnv gives fixture executables OS paths, without the caller's application settings.
func RuntimeEnv() []string {
	return inherited("PATH", "SystemRoot", "WINDIR", "PATHEXT", "COMSPEC", "TMP", "TEMP", "TMPDIR")
}

// BuildEnv carries the checkout-local toolchain settings. Module and transport
// proxies are bootstrap inputs only when they have no embedded credentials.
func BuildEnv() []string {
	env := append(RuntimeEnv(), inherited(
		"GOROOT", "GOCACHE", "GOPATH", "GOMODCACHE", "GOTMPDIR", "GOWORK",
		"GOOS", "GOARCH", "GOMAXPROCS", "GOMEMLIMIT", "CGO_ENABLED", "CC", "CXX",
		"XDG_CONFIG_HOME", "TEST_TELEMETRY_DIR", "NO_PROXY", "no_proxy",
	)...)
	env = append(env, "GOENV=off", "GOAUTH=off", "GOTOOLCHAIN=local")
	for _, key := range []string{"GOPROXY", "HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		value := os.Getenv(key)
		if value != "" {
			if publicProxy(key, value) {
				env = append(env, key+"="+value)
			} else if key == "GOPROXY" {
				// Keep private module names off the public default proxy.
				env = append(env, "GOPROXY=off")
			}
		}
	}
	return env
}

func publicProxy(key, value string) bool {
	parts := []string{value}
	if key == "GOPROXY" {
		parts = strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '|' })
	}
	for _, part := range parts {
		if key == "GOPROXY" && (part == "off" || part == "direct") {
			continue
		}
		u, err := url.Parse(part)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return false
		}
		if key == "GOPROXY" && u.Scheme == "file" && u.Path != "" {
			continue
		}
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return false
		}
	}
	return len(parts) > 0
}

func inherited(keys ...string) []string {
	// A nil Cmd.Env would silently inherit the entire parent environment.
	env := []string{}
	for _, k := range keys {
		if value, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+value)
		}
	}
	return env
}
