// Package e2e builds and runs the actual binary (cmd/server) to verify it.
//
// When go test is given -test.gocoverdir (scripts/coverage.sh), the binary is built with -cover and
// writes coverage to the same directory, so the main package is included in the overall coverage.
package e2e_test

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"kube-dynamic-dns/test/testutil"
)

var binary string

func TestMain(m *testing.M) {
	flag.Parse()
	code, err := build()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code(m))
}

// build builds the server binary into a temporary directory.
func build() (func(*testing.M) int, error) {
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return nil, fmt.Errorf("go env GOMOD: %w", err)
	}
	root := filepath.Dir(strings.TrimSpace(string(out)))

	tmp, err := os.MkdirTemp("", "kdd-e2e-")
	if err != nil {
		return nil, err
	}
	binary = filepath.Join(tmp, "server")

	args := []string{"build", "-o", binary}
	if coverDir() != "" {
		args = append(args, "-cover", "-coverpkg=./cmd/...,./internal/...,./web/...")
	}
	cmd := exec.Command("go", append(args, "./cmd/server")...)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(tmp)
		return nil, fmt.Errorf("go build: %w\n%s", err, out)
	}
	return func(m *testing.M) int {
		defer os.RemoveAll(tmp)
		return m.Run()
	}, nil
}

// coverDir returns the value of go test's -test.gocoverdir ("" if unset).
func coverDir() string {
	if f := flag.Lookup("test.gocoverdir"); f != nil {
		return f.Value.String()
	}
	return ""
}

func command(t *testing.T, env ...string) *exec.Cmd {
	cmd := exec.Command(binary)
	cmd.Dir = t.TempDir() // a directory without a .env file
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	if d := coverDir(); d != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+d)
	}
	return cmd
}

func TestBinaryGracefulShutdown(t *testing.T) {
	port := testutil.FreePort(t)
	cmd := command(t,
		"APP_ENV=test", "GIN_MODE=release",
		"PORT="+strconv.Itoa(port), "DATA_DIR="+t.TempDir(),
	)
	testutil.NoErr(t, cmd.Start())

	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if resp, err := http.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			cmd.Process.Kill()
			t.Fatal("server did not become healthy")
		}
		time.Sleep(50 * time.Millisecond)
	}

	testutil.NoErr(t, cmd.Process.Signal(syscall.SIGTERM))
	testutil.NoErr(t, cmd.Wait()) // exit code 0
}

func TestBinaryExitsOnInvalidConfig(t *testing.T) {
	cmd := command(t, "APP_ENV=bogus")
	out, err := cmd.CombinedOutput()

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("err = %v, want exit code 1\n%s", err, out)
	}
	if !strings.Contains(string(out), "invalid APP_ENV") {
		t.Errorf("output = %q, want invalid APP_ENV message", out)
	}
}
