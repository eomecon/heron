package env

// This file tests the docker transport against a fake `docker` executable.
// It verifies the exact argv we build (run/exec/rm), exit-code propagation,
// env injection, working directory and timeouts without needing a daemon.
// A real-daemon check lives in scripts/verify-docker.sh.

import "os"
import "path/filepath"
import "strings"
import "testing"
import "time"

// fakeDocker writes a shell script that logs its argv and emulates the three
// subcommands we use. The exec branch actually runs the command, so exit codes
// and output are real rather than canned.
func fakeDocker(t *testing.T, logPath string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "docker")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$HERON_FAKE_DOCKER_LOG"
sub="$1"; shift
case "$sub" in
  run)
    exit 0
    ;;
  exec)
    while [ $# -gt 0 ]; do
      case "$1" in
        -w) shift 2 ;;
        -e) shift 2 ;;
        *) break ;;
      esac
    done
    container="$1"; shift
    # The interpreter args come before the command; keep the last one.
    while [ $# -gt 1 ]; do shift 1; done
    cmd="$1"
    if [ -n "$HERON_FAKE_EXEC_DIR" ]; then cd "$HERON_FAKE_EXEC_DIR" || exit 90; fi
    exec sh -c "$cmd"
    ;;
  rm)
    exit 0
    ;;
esac
exit 0
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("writing fake docker: %v", err)
	}
	return path
}

func readLog(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("reading log: %v", err)
	}
	out := []string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func TestDockerExecuteBuildsCorrectArgv(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("HERON_FAKE_DOCKER_LOG", logPath)
	bin := fakeDocker(t, logPath)

	d := &Docker{
		ContainerID: "fake-container",
		Image:       "img:1",
		Cwd:         "/testbed",
		Env:         map[string]string{"PAGER": "cat", "LESS": "-R"},
		Timeout:     5 * time.Second,
		Interpreter: []string{"bash", "-c"},
		Executable:  bin,
	}

	out := d.Execute(map[string]any{"command": "echo hello"})
	if out.Returncode != 0 {
		t.Fatalf("returncode = %d, output = %q", out.Returncode, out.Output)
	}
	if !strings.Contains(out.Output, "hello") {
		t.Fatalf("output = %q", out.Output)
	}

	lines := readLog(t, logPath)
	if len(lines) != 1 {
		t.Fatalf("argv lines = %d, want 1: %#v", len(lines), lines)
	}
	got := lines[0]
	for _, want := range []string{
		"exec",
		"-w /testbed",
		"-e PAGER=cat",
		"-e LESS=-R",
		"fake-container",
		"bash -c",
		"echo hello",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("argv missing %q: %s", want, got)
		}
	}
	// The command must be the last token, after the interpreter.
	if !strings.HasSuffix(got, "echo hello") {
		t.Fatalf("command is not last: %s", got)
	}
}

func TestDockerExecutePropagatesExitCode(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("HERON_FAKE_DOCKER_LOG", logPath)
	d := &Docker{ContainerID: "c", Cwd: "/", Timeout: 5 * time.Second,
		Interpreter: []string{"bash", "-c"}, Executable: fakeDocker(t, logPath)}

	out := d.Execute(map[string]any{"command": "echo oops >&2; exit 7"})
	if out.Returncode != 7 {
		t.Fatalf("returncode = %d, want 7", out.Returncode)
	}
	// docker exec merges the container's stdout and stderr onto ours.
	if !strings.Contains(out.Output, "oops") {
		t.Fatalf("stderr was lost: %q", out.Output)
	}
	if out.ExceptionInfo != "" {
		t.Fatalf("exception_info = %q", out.ExceptionInfo)
	}
}

func TestDockerExecuteHonorsWorkingDirectory(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("HERON_FAKE_DOCKER_LOG", logPath)
	// The fake runs the command locally, so it needs a real directory to cd to.
	workDir := t.TempDir()
	t.Setenv("HERON_FAKE_EXEC_DIR", workDir)

	d := &Docker{ContainerID: "c", Cwd: "/testbed", Timeout: 5 * time.Second,
		Interpreter: []string{"bash", "-c"}, Executable: fakeDocker(t, logPath)}

	out := d.Execute(map[string]any{"command": "pwd"})
	if !strings.Contains(out.Output, workDir) {
		t.Fatalf("cwd was not applied: %q", out.Output)
	}
	// And the -w flag we asked docker for must be in the argv.
	if !strings.Contains(readLog(t, logPath)[0], "-w /testbed") {
		t.Fatalf("argv = %s", readLog(t, logPath)[0])
	}
}

func TestDockerExecuteTimeout(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("HERON_FAKE_DOCKER_LOG", logPath)
	d := &Docker{ContainerID: "c", Cwd: "/", Timeout: 400 * time.Millisecond,
		Interpreter: []string{"bash", "-c"}, Executable: fakeDocker(t, logPath)}

	began := time.Now()
	out := d.Execute(map[string]any{"command": "sleep 5"})
	spent := time.Since(began)

	if out.Returncode != -1 {
		t.Fatalf("returncode = %d, want -1", out.Returncode)
	}
	if !strings.Contains(out.ExceptionInfo, "timed out") {
		t.Fatalf("exception_info = %q", out.ExceptionInfo)
	}
	if spent > 3*time.Second {
		t.Fatalf("timeout did not cut the command short: %v", spent)
	}
}

func TestDockerForwardEnvSkipsUnset(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("HERON_FAKE_DOCKER_LOG", logPath)
	t.Setenv("HERON_PRESENT", "yes")
	os.Unsetenv("HERON_ABSENT")

	d := &Docker{
		ContainerID: "c",
		Cwd:         "/",
		ForwardEnv:  []string{"HERON_PRESENT", "HERON_ABSENT"},
		Timeout:     5 * time.Second,
		Interpreter: []string{"bash", "-c"},
		Executable:  fakeDocker(t, logPath),
	}
	d.Execute(map[string]any{"command": "true"})

	argv := readLog(t, logPath)[0]
	if !strings.Contains(argv, "-e HERON_PRESENT=yes") {
		t.Fatalf("a set variable was not forwarded: %s", argv)
	}
	if strings.Contains(argv, "HERON_ABSENT") {
		t.Fatalf("an unset variable was forwarded: %s", argv)
	}
}

func TestDockerStartBuildsRunArgv(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("HERON_FAKE_DOCKER_LOG", logPath)
	bin := fakeDocker(t, logPath)

	// The fake daemon returns an empty container id, so NewDocker succeeds with
	// an empty id; that is enough to inspect the argv it used to start.
	d, err := NewDocker(Docker{
		Image:        "img:1",
		Cwd:          "/testbed",
		Executable:   bin,
		RunArgs:      []string{"--rm", "--platform", "linux/amd64"},
		ContainerTTL: "1h",
	})
	if err != nil {
		t.Fatalf("NewDocker: %v", err)
	}
	defer d.Close()

	lines := readLog(t, logPath)
	if len(lines) < 1 {
		t.Fatal("no docker run was issued")
	}
	start := lines[0]
	for _, want := range []string{
		"run -d",
		"-w /testbed",
		"--rm",
		"--platform linux/amd64",
		"img:1",
		"sleep 1h",
	} {
		if !strings.Contains(start, want) {
			t.Fatalf("run argv missing %q: %s", want, start)
		}
	}
	if !strings.Contains(start, "--name heron-") {
		t.Fatalf("container was not named heron-*: %s", start)
	}
}

func TestDockerCloseRemovesContainer(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("HERON_FAKE_DOCKER_LOG", logPath)
	d := &Docker{ContainerID: "abc123", Executable: fakeDocker(t, logPath), Timeout: time.Second}
	d.Close()

	lines := readLog(t, logPath)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "rm -f abc123") {
		t.Fatalf("argv = %#v", lines)
	}
	if d.ContainerID != "" {
		t.Fatal("container id survived Close")
	}
	// A second Close must not issue another rm.
	d.Close()
	if len(readLog(t, logPath)) != 1 {
		t.Fatal("second Close issued another rm")
	}
}
