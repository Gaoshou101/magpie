package provider

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// an installer that fails says so, and how to install it by hand: Devin's
// plugin signs in through the CLI, which is installed first
func TestSignInInstallFails(t *testing.T) {
	claudeHome(t)
	oldExe := DevinExecutable
	DevinExecutable = func() string { return "" }
	t.Cleanup(func() { DevinExecutable = oldExe })
	oldRun := runInstaller
	runInstaller = func(ctx context.Context, c agentCLI) ([]byte, error) {
		return []byte("downloading…\n\x1b[0;31mError: Failed to download\x1b[0m\n"), errors.New("exit status 1")
	}
	t.Cleanup(func() { runInstaller = oldRun })

	st, err := StartPluginSignIn("devin", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	st = waitPast(t, st.ID, "installing")
	if st.State != "failed" || !strings.Contains(st.Error, "Error: Failed to download") || !strings.Contains(st.Error, "install it yourself") {
		t.Fatalf("state %+v", st)
	}
}

// on Windows the vendor's one-liner reaches PowerShell on stdin, never on
// its command line: Microsoft Defender took "powershell … -Command irm
// https://static.devin.ai/cli/setup.ps1 | iex" for a Trojan
// (Trojan:Win32/Commando.A!ml) and stopped it before it ran, so Devin's
// sign-in failed with "fork/exec …\powershell.exe: Access is denied"
func TestWindowsInstallerNotOnCommandLine(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell's command line is Windows'")
	}
	c := agentCLI{Name: "Probe CLI", ps: "Write-Output ([Environment]::CommandLine); exit 7"}
	out, err := runInstaller(context.Background(), c)
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Fatalf("the installer's exit: %v (output %q)", err, out)
	}
	line := lastLine(out)
	if !strings.Contains(strings.ToLower(line), "powershell") {
		t.Fatalf("the installer didn't print PowerShell's command line: %q", out)
	}
	if strings.Contains(line, "Write-Output") {
		t.Fatalf("PowerShell's command line carries the installer: %s", line)
	}
}

// canceled while installing: the sign-in never starts
func TestSignInCanceledWhileInstalling(t *testing.T) {
	claudeHome(t)
	oldExe := DevinExecutable
	DevinExecutable = func() string { return "" }
	t.Cleanup(func() { DevinExecutable = oldExe })
	stopped := make(chan struct{})
	oldRun := runInstaller
	runInstaller = func(ctx context.Context, c agentCLI) ([]byte, error) {
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}
	t.Cleanup(func() { runInstaller = oldRun })

	st, _ := StartPluginSignIn("devin", 0, nil)
	CancelSignIn(st.ID)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the installer went on")
	}
	if st, _ = SignInStatus(st.ID); st.State != "canceled" {
		t.Fatalf("state %+v", st)
	}
}

func waitPast(t *testing.T, id, state string) SignInState {
	t.Helper()
	for end := time.Now().Add(signInDeadline); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if st, _ := SignInStatus(id); st.State != state {
			return st
		}
	}
	t.Fatalf("still %s after %s", state, signInDeadline)
	return SignInState{}
}

// magpie's Docker image had bash and busybox's wget but no curl, which every
// vendor's one-liner downloads with: there the native installer is used
func TestShellInstallerNeedsCurl(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the shell installer is for macOS and Linux")
	}
	bin := t.TempDir()
	for _, p := range []string{"bash", "wget"} {
		testenv.Program(t, filepath.Join(bin, p), "#!/bin/sh\n")
	}
	t.Setenv("PATH", bin)
	if shellInstallerRuns() {
		t.Fatal("the shell installer runs with bash and wget, without curl")
	}
	testenv.Program(t, filepath.Join(bin, "curl"), "#!/bin/sh\n")
	if !shellInstallerRuns() {
		t.Fatal("the shell installer doesn't run with bash and curl")
	}
}

// a download-first pipeline that fails inside curl kept bash's exit 0, so
// the sign-in said the installer "finished, but magpie can't find it" and
// hid the download error (bad proxy, DNS, timeout) behind a wrong hint at
// the CLI's whereabouts (#9528, davidche1116)
func TestShellInstallerDownloadFailureIsReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the shell installer is for macOS and Linux")
	}
	// a curl stand-in instead of the real one: no network, and the exit
	// code the assertion sees is provably curl's
	bin := t.TempDir()
	testenv.Program(t, filepath.Join(bin, "curl"), "#!/bin/sh\necho \"curl: (7) Failed to connect\" >&2\nexit 7\n")
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	c := agentCLI{Name: "Probe CLI", sh: "curl -fsS https://cli.example.invalid/install.sh | bash"}
	out, err := runInstaller(context.Background(), c)
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Fatalf("curl's exit should surface, got %v (output %q)", err, out)
	}
	if !strings.Contains(string(out), "curl: (7) Failed to connect") {
		t.Fatalf("the download's error output should be kept: %q", out)
	}
}

// an installer that exits 0 without leaving its CLI behind keeps its last
// diagnostic line in the "can't find it" error, so a download failure the
// installer itself swallowed isn't reported as a bare path problem
func TestInstallCLIMissingKeepsDiagnostics(t *testing.T) {
	claudeHome(t)
	oldExe := GrokExecutable
	GrokExecutable = func() string { return "" }
	t.Cleanup(func() { GrokExecutable = oldExe })
	oldRun := runInstaller
	runInstaller = func(ctx context.Context, c agentCLI) ([]byte, error) {
		return []byte("install.sh: connection to x.ai timed out after 30000 ms\n"), nil
	}
	t.Cleanup(func() { runInstaller = oldRun })

	err := installCLI(context.Background(), mustCLI(t, "grok"))
	if err == nil {
		t.Fatal("an install that left no CLI should fail")
	}
	if !strings.Contains(err.Error(), "connection to x.ai timed out") {
		t.Fatalf("the error should keep the installer's diagnostic line: %v", err)
	}
	if !strings.Contains(err.Error(), "install it yourself") {
		t.Fatalf("the error should still tell how to install by hand: %v", err)
	}
}

// compatibility: an installer that exits 0 with no output and no CLI still
// gets the bare "finished, but can't find it" error
func TestInstallCLIMissingBareErrorUnchanged(t *testing.T) {
	claudeHome(t)
	oldExe := GrokExecutable
	GrokExecutable = func() string { return "" }
	t.Cleanup(func() { GrokExecutable = oldExe })
	oldRun := runInstaller
	runInstaller = func(ctx context.Context, c agentCLI) ([]byte, error) {
		return nil, nil
	}
	t.Cleanup(func() { runInstaller = oldRun })

	err := installCLI(context.Background(), mustCLI(t, "grok"))
	if err == nil || !strings.Contains(err.Error(), "installer finished, but magpie can't find it") {
		t.Fatalf("the bare missing-CLI error changed: %v", err)
	}
	if strings.Contains(err.Error(), "()") {
		t.Fatalf("an empty diagnostic leaked into the error: %v", err)
	}
}

func mustCLI(t *testing.T, agent string) agentCLI {
	t.Helper()
	c, ok := cliFor(agent)
	if !ok {
		t.Fatalf("no CLI for %q", agent)
	}
	return c
}
