//go:build windows || darwin

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSplitCLICommand(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`pull qwen3:0.6b`, []string{"pull", "qwen3:0.6b"}},
		{`ollamax run model "hello world"`, []string{"ollamax", "run", "model", "hello world"}},
		{`import "C:\Users\30500\Downloads\a b.gguf" --name test`, []string{"import", `C:\Users\30500\Downloads\a b.gguf`, "--name", "test"}},
		{`chats rename id 'New Title'`, []string{"chats", "rename", "id", "New Title"}},
		{`import "C:\a b\\" --name test`, []string{"import", `C:\a b\`, "--name", "test"}},
		{`run m "say \"hi\""`, []string{"run", "m", `say "hi"`}},
	}
	for _, tc := range cases {
		got, err := SplitCLICommand(tc.in)
		if err != nil || strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("SplitCLICommand(%q) = %v (%v), want %v", tc.in, got, err, tc.want)
		}
	}
	if _, err := SplitCLICommand(`run "unclosed`); err == nil {
		t.Error("expected unclosed quote error")
	}
}

func TestCLIConsoleExecLifecycle(t *testing.T) {
	origRun := runCLIProcess
	defer func() { runCLIProcess = origRun }()
	t.Setenv("OLLAMAX_CLI_PATH", os.Args[0])

	runCLIProcess = func(ctx context.Context, exe string, args []string, out io.Writer) (int, error) {
		if args[0] == "failcmd" {
			return 3, errors.New("exit 3")
		}
		if args[0] == "list" {
			out.Write([]byte("\x1b[32mok model\x1b[0m\n"))
			return 0, nil
		}
		<-ctx.Done()
		return -1, ctx.Err()
	}

	mgr := &cliConsoleManagerT{runs: map[string]*cliConsoleRun{}}
	run, err := mgr.start("ollamax list")
	if err != nil {
		t.Fatalf("start list: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := run.snapshot()
		if snap.Status != "running" {
			if snap.Status != "done" || snap.ExitCode == nil || *snap.ExitCode != 0 {
				t.Fatalf("unexpected result: %+v", snap)
			}
			if !strings.Contains(snap.Output, "ok model") || strings.Contains(snap.Output, "\x1b") {
				t.Fatalf("ANSI not stripped cleanly: %q", snap.Output)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if run.snapshot().Status != "done" {
		t.Fatal("list run did not finish in time")
	}

	// Disallowed verbs rejected.
	for _, bad := range []string{"serve --port 1234", "sh -c ls", "cmd /c whoami", "", `"unclosed`, "pull foo; echo hacked", "run m `whoami`"} {
		if _, err := parseCLIArgs(bad); err == nil {
			t.Errorf("expected rejection for %q", bad)
		}
	}

	// HTTP routes with auth: unauthenticated should be 403.
	s := &Server{Token: "secret-token"}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cli/exec", strings.NewReader(`{"command":"list"}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated status = %d, want 403", rec.Code)
	}

	// Authenticated call succeeds and returns JSON snapshot.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cli/exec", strings.NewReader(`{"command":"list"}`))
	req.AddCookie(&http.Cookie{Name: "token", Value: "secret-token"})
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("auth status = %d body=%s", rec.Code, rec.Body.String())
	}
	var snap cliConsoleSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil || snap.ID == "" {
		t.Fatalf("bad snapshot json: %s (%v)", rec.Body.String(), err)
	}
}

func TestCLIOpenTerminalAllowsEmptyInteractiveMenu(t *testing.T) {
	orig := launchTerminalProcess
	defer func() { launchTerminalProcess = orig }()
	t.Setenv("OLLAMAX_CLI_PATH", os.Args[0])

	var gotExe string
	var gotArgs []string
	launchTerminalProcess = func(exe string, args []string) error {
		gotExe = exe
		gotArgs = args
		return nil
	}

	s := &Server{Token: "secret-token"}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cli/open-terminal", strings.NewReader(`{"command":""}`))
	req.AddCookie(&http.Cookie{Name: "token", Value: "secret-token"})
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotExe == "" || len(gotArgs) != 0 {
		t.Fatalf("expected bare ollamax launch, exe=%q args=%v", gotExe, gotArgs)
	}

	// Reject injection in real-terminal path too.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cli/open-terminal", strings.NewReader(`{"command":"pull foo; calc"}`))
	req.AddCookie(&http.Cookie{Name: "token", Value: "secret-token"})
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("injection status=%d, want 400", rec.Code)
	}
}
