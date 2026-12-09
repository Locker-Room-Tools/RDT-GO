package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestRunDataMountComposeModel(t *testing.T) {
	docker, err := exec.LookPath("docker")
	if err == nil {
		err = exec.CommandContext(t.Context(), docker, "compose", "version").Run()
	}
	if err != nil {
		if os.Getenv("RDT_REQUIRE_COMPOSE") == "1" {
			t.Fatalf("Docker Compose CLI is required: %v", err)
		}
		t.Skipf("Docker Compose CLI unavailable: %v", err)
	}
	for _, key := range []string{"POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB", "RDT_MOUNT_TEST"} {
		t.Setenv(key, "fixture")
	}
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")

	const bind = "./data space-${RDT_MOUNT_TEST}"
	const maskedBase = "services: {}\nvolumes:\n" +
		"  shared: {name: inherited-data, driver: local, driver_opts: {type: tmpfs}, labels: {origin: base}}\n" +
		"  hidden: {name: hidden-data}\n"
	const keptVolume = "kept: {external: true, name: kept-data}"
	const resetTail = " # keep\n\n# extension comment\nx-note: unchanged\n"
	for _, tc := range []struct {
		name, preset, target, flag, source, base, override, existingName string
		sectionReset                                                     string
		masked                                                           bool
	}{
		{name: "redis default", preset: "redis", target: "/data", source: "redis-data"},
		{name: "postgres default", preset: "postgres", target: "/var/lib/postgresql/data", source: "postgres-data"},
		{name: "redis new named", preset: "redis", target: "/data", flag: "--data-volume", source: "cache_custom"},
		{name: "postgres new named", preset: "postgres", target: "/var/lib/postgresql/data", flag: "--data-volume", source: "db.custom"},
		{name: "redis relative bind", preset: "redis", target: "/data", flag: "--data-bind", source: bind,
			base: "services: {}\n"},
		{name: "postgres Windows bind", preset: "postgres", target: "/var/lib/postgresql/data", flag: "--data-bind", source: `C:\db data\${RDT_MOUNT_TEST}`},
		{name: "redis standalone existing", preset: "redis", target: "/data", flag: "--data-volume", source: "redis-data",
			override: "volumes: {redis-data: {external: true, name: standalone}} # keep\n", existingName: "standalone"},
		{name: "postgres base existing", preset: "postgres", target: "/var/lib/postgresql/data", flag: "--data-volume", source: "shared",
			base: "services: {}\nvolumes: {shared: {external: true, name: base-data}} # keep\n", existingName: "base-data"},
		{name: "redis override existing", preset: "redis", target: "/data", flag: "--data-volume", source: "shared",
			base: "services: {}\n", override: "volumes: {shared: {external: true, name: override-data}} # keep\n", existingName: "override-data"},
		{name: "postgres merged and network", preset: "postgres", target: "/var/lib/postgresql/data", flag: "--data-volume", source: "shared",
			base:     "services: {}\nvolumes: {shared: {name: original}}\nnetworks: {backend: {}}\n",
			override: "volumes: {shared: {external: true, name: merged-data}} # keep\n", existingName: "merged-data"},
		{name: "redis volume masked by section override", preset: "redis", target: "/data", flag: "--data-volume", source: "shared",
			base: maskedBase, override: "volumes: !override {" + keptVolume + "} # keep\n", masked: true},
		{name: "postgres volume masked by entry reset", preset: "postgres", target: "/var/lib/postgresql/data", flag: "--data-volume", source: "shared",
			base: maskedBase, override: "volumes:\n  shared: !reset null # keep\n  hidden: !reset null\n  " + keptVolume + "\n", masked: true},
		{name: "redis volume masked by section reset null", preset: "redis", target: "/data", flag: "--data-volume", source: "shared",
			base: maskedBase, override: "volumes: !reset null" + resetTail, sectionReset: "!reset null", masked: true},
		{name: "postgres volume masked by section reset map", preset: "postgres", target: "/var/lib/postgresql/data", flag: "--data-volume", source: "shared",
			base: maskedBase, override: "volumes: !reset {}" + resetTail, sectionReset: "!reset {}", masked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			output := filepath.Join(dir, "compose.yaml")
			args := []string{"add", tc.preset, "-f", output}
			composeArgs := []string{"compose", "--ansi", "never", "--project-name", "rdt-mount-test"}
			if tc.masked {
				composeArgs = append(composeArgs, "--all-resources")
			}
			base := filepath.Join(dir, "base.yaml")
			if tc.base != "" {
				writeTUIFile(t, base, tc.base)
				args = append(args, "--base", base)
				composeArgs = append(composeArgs, "-f", base)
			}
			if tc.override != "" {
				writeTUIFile(t, output, tc.override)
			}
			if tc.flag != "" {
				args = append(args, tc.flag, tc.source)
			}
			network := "default"
			if strings.Contains(tc.base, "backend") {
				network = "backend"
				args = append(args, "--network", network)
			}
			var preview bytes.Buffer
			if err := run(append(args, "--dry-run"), nil, &preview); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(preview.String(), tc.target) ||
				!strings.Contains(preview.String(), strings.ReplaceAll(tc.source, "$", "$$")) {
				t.Fatalf("preview is missing the selected mount: %s", &preview)
			}
			if tc.override != "" {
				checkTUIFile(t, output, tc.override)
			} else if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatalf("preview created Compose: %v", err)
			}
			if err := run(args, nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			if tc.base != "" {
				checkTUIFile(t, base, tc.base)
			}
			written, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if tc.sectionReset != "" {
				want := strings.Replace(tc.override, tc.sectionReset, "!override {shared: {}}", 1)
				if !bytes.Contains(written, []byte(want)) {
					t.Fatalf("expected only the reset value to change: %s", written)
				}
			} else if tc.masked {
				if !bytes.Contains(written, []byte(keptVolume)) || !bytes.Contains(written, []byte("# keep")) {
					t.Fatalf("unrelated overlay content changed: %s", written)
				}
			} else if !bytes.Contains(written, []byte(tc.override)) ||
				(tc.existingName != "" && bytes.Contains(bytes.Replace(written, []byte(tc.override), nil, 1), []byte("\nvolumes:"))) {
				t.Fatalf("existing volume definition changed: %s", written)
			}

			composeArgs = append(composeArgs, "-f", output, "config", "--format", "json")
			data, err := exec.CommandContext(t.Context(), docker, composeArgs...).CombinedOutput()
			if err != nil {
				t.Fatalf("docker %v: %v\n%s", composeArgs, err, data)
			}
			var model struct {
				Services map[string]struct {
					Volumes  []struct{ Type, Source, Target string }
					Networks map[string]json.RawMessage
				}
				Volumes map[string]struct {
					Name       string
					External   bool
					Driver     string
					DriverOpts map[string]string `json:"driver_opts"`
					Labels     map[string]string
				}
			}
			if err := json.Unmarshal(data, &model); err != nil {
				t.Fatalf("read Compose config: %v\n%s", err, data)
			}
			service := model.Services[tc.preset]
			wantKind, wantSource, wantDefinitions := "volume", tc.source, 1
			if tc.masked {
				if volume := model.Volumes[tc.source]; volume.Name != "rdt-mount-test_shared" || volume.External ||
					volume.Driver != "" || len(volume.DriverOpts) != 0 || len(volume.Labels) != 0 {
					t.Fatalf("expected a fresh default volume, got %+v", volume)
				}
				if tc.sectionReset == "" {
					wantDefinitions = 2
					if kept := model.Volumes["kept"]; !kept.External || kept.Name != "kept-data" {
						t.Fatalf("unrelated volume changed: %+v", kept)
					}
				}
			}
			if tc.flag == "--data-bind" {
				wantKind, wantDefinitions = "bind", 0
				if tc.source == bind {
					wantSource = filepath.Join(dir, strings.TrimPrefix(bind, "./"))
					if _, err := os.Stat(wantSource); !os.IsNotExist(err) {
						t.Fatalf("bind directory should remain absent: %v", err)
					}
				}
			}
			if mounts := service.Volumes; len(mounts) != 1 || mounts[0].Type != wantKind ||
				strings.ReplaceAll(mounts[0].Source, "$$", "$") != wantSource || mounts[0].Target != tc.target {
				t.Fatalf("mounts = %+v, want %s %q at %q", mounts, wantKind, wantSource, tc.target)
			}
			_, attached := service.Networks[network]
			if !attached || len(model.Volumes) != wantDefinitions {
				t.Fatalf("unexpected networks or volume declarations: %s", data)
			}
			if tc.existingName != "" {
				if volume := model.Volumes[tc.source]; !volume.External || volume.Name != tc.existingName {
					t.Fatalf("existing volume = %+v, want external %q", volume, tc.existingName)
				}
			}
		})
	}
}

func TestRunRejectsSharedVolumeReset(t *testing.T) {
	for _, section := range []string{"&shared_volumes {shared: !reset null}", "&shared_volumes !reset {}"} {
		t.Run(section, func(t *testing.T) {
			dir := t.TempDir()
			base, override := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "compose.yaml")
			const originalBase = "services: {}\nvolumes: {shared: {}}\n"
			originalOverride := "volumes: " + section + "\nx-extension: {volumes: *shared_volumes}\n"
			writeTUIFile(t, base, originalBase)
			writeTUIFile(t, override, originalOverride)

			err := run([]string{"add", "redis", "--base", base, "-f", override, "--data-volume", "shared"}, nil, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "cannot safely edit a shared volumes override") {
				t.Fatalf("expected shared volume mapping to be rejected, got %v", err)
			}
			checkTUIFile(t, base, originalBase)
			checkTUIFile(t, override, originalOverride)
		})
	}
}

func TestRunRejectsInvalidDataMount(t *testing.T) {
	for _, tc := range []struct {
		preset string
		flags  []string
		want   string
	}{
		{"redis", []string{"--data-volume", "bad/key"}, "requires a Compose key"},
		{"redis", []string{"--data-volume", ""}, "requires a Compose key"},
		{"postgres", []string{"--data-bind", "\x1b"}, "requires a non-empty host path"},
		{"postgres", []string{"--data-bind", ""}, "requires a non-empty host path"},
		{"redis", []string{"--data-bind", "./data", "--data-volume", "cache"}, "cannot be combined"},
		{"mysql", []string{"--data-volume", "db"}, "only be selected for the built-in"},
	} {
		target := filepath.Join(t.TempDir(), "compose.yaml")
		args := append([]string{"add", tc.preset, "-f", target}, tc.flags...)
		err := run(args, nil, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v = %v, want %q", args, err, tc.want)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("rejected mount wrote Compose: %v", err)
		}
	}
}

func TestWizardDataMount(t *testing.T) {
	for _, answer := range []struct{ input, want string }{
		{"1\nshared", "source: shared"},
		{"2\n./cache data", "source: ./cache data"},
	} {
		target := filepath.Join(t.TempDir(), "compose.yaml")
		const original = "volumes: {shared: {name: keep-this}}\n"
		writeTUIFile(t, target, original)
		var preview bytes.Buffer
		input := strings.NewReader("\n\n\n" + answer.input + "\nyes\n")
		if err := run([]string{"wizard", "redis", "-f", target}, input, &preview); err != nil {
			t.Fatal(err)
		}
		written, err := os.ReadFile(target)
		if err != nil || !strings.Contains(string(written), original) || !strings.Contains(string(written), answer.want) ||
			!strings.Contains(preview.String(), answer.want) || !strings.Contains(preview.String(), "Applied the Compose plan") {
			t.Fatalf("wizard mount %q: preview %q, output %q, error %v", answer.input, &preview, written, err)
		}
	}
}

func TestServiceTUIDataMount(t *testing.T) {
	t.Chdir(t.TempDir())
	const original = "services: {}\n"
	writeTUIFile(t, "compose.yaml", original)
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.openRedis()
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("redis · Data mount")
	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("Compose volume key")
	ui.typeText("cache")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Data mount (volume)")
	ui.press(tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor(`Data mount (volume) "cache"`)
	checkTUIFile(t, "compose.yaml", original)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Applied redis.")

	ui.typeText("/POSTGRES")
	ui.waitFor("Search ID: POSTGRES")
	ui.press(tcell.KeyEnter)
	if frame := ui.waitFor("postgres · Parameters"); strings.Contains(frame, "Data mount (volume)") {
		t.Fatalf("the next preset retained Redis's data mount choice: %s", frame)
	}
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("postgres-data: {}")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Applied postgres.")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()

	written, err := os.ReadFile("compose.yaml")
	if err != nil || !strings.Contains(string(written), "source: cache") || !strings.Contains(string(written), "postgres-data:/var/lib/postgresql/data") {
		t.Fatalf("consecutive applies = %q, %v", written, err)
	}
}
