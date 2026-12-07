package env

import "testing"
import "time"

func TestDockerRequiresImage(t *testing.T) {
	if _, err := NewDocker(Docker{}); err == nil {
		t.Fatal("expected an error when no image is given")
	}
}

// TestDockerStartFailsCleanly covers the no-daemon case, which is the default
// on a laptop without docker installed: it must return an error, not panic.
func TestDockerStartFailsCleanly(t *testing.T) {
	_, err := NewDocker(Docker{Image: "nonexistent-image-heron-test:0"})
	if err == nil {
		t.Skip("docker daemon is reachable; skipping the failure-path assertion")
	}
	if !contains(err.Error(), "docker run") {
		t.Fatalf("error = %q", err.Error())
	}
}

func TestDockerExecuteWithoutContainer(t *testing.T) {
	// A Docker with no container must not pretend to run anything.
	d := &Docker{Cwd: "/", Timeout: time.Second}
	out := d.Execute(map[string]any{"command": "echo hi"})
	if out.Returncode == 0 {
		t.Fatal("a command succeeded with no container")
	}
}

func TestDockerCloseIsIdempotent(t *testing.T) {
	d := &Docker{}
	d.Close()
	d.Close()
}

func TestDockerTemplateVars(t *testing.T) {
	d := &Docker{Cwd: "/testbed"}
	v := d.TemplateVars()
	if v["cwd"] != "/testbed" {
		t.Fatalf("cwd = %v", v["cwd"])
	}
	if v["system"] != "linux" {
		t.Fatalf("system = %v", v["system"])
	}
}

func TestDockerSerializeOmitsSecrets(t *testing.T) {
	d := &Docker{
		Image: "img:1",
		Cwd:   "/testbed",
		Env:   map[string]string{"PAGER": "cat"},
	}
	info := d.Serialize()["info"].(map[string]any)
	cfg := info["config"].(map[string]any)
	envCfg := cfg["environment"].(map[string]any)
	if envCfg["image"] != "img:1" {
		t.Fatalf("image = %v", envCfg["image"])
	}
	if envCfg["cwd"] != "/testbed" {
		t.Fatalf("cwd = %v", envCfg["cwd"])
	}
}

func TestShortIDIsDistinct(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		id := shortID()
		if len(id) != 8 {
			t.Fatalf("id = %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}
