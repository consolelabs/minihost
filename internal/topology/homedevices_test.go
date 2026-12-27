package topology

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// routerSays runs the script itself against a router that is made up.
func routerSays(t *testing.T, gather string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "asus_mesh"), 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{"__init__.py": "", "cli.py": "def gather_clients():\n    " + gather + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, "asus_mesh", file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/usr/bin/python3", "-c", homeDevicesPy)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+dir)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

const noaClients = `return {"nodes": [
  {"alias": "Upstairs", "level": "0", "clients": [{"mac": "02:00:5E:00:53:01", "name": "Guest phone", "vendor": "", "ip": "192.0.2.41", "rssi": "-63", "band": "5G"}, {"mac": "00:00:5e:00:53:02", "name": "?", "vendor": "Espressif", "ip": "192.0.2.42", "rssi": "-59", "band": "2G"}]},
  {"alias": "Hall", "level": "1", "clients": [{"mac": "00:00:5e:00:53:03", "name": "Hall iPad", "vendor": "Apple", "ip": "192.0.2.43", "rssi": "-51", "band": "5G"}]}],
  "wired": [{"mac": "00:00:5e:00:53:05", "name": "Studio mini", "vendor": "Apple", "ip": "192.0.2.10"}],
  "offline": [{"mac": "00:00:5e:00:53:04", "name": "00:00:5E:00:53:04", "vendor": "Sony", "ip": "192.0.2.44"}]}`

func TestTheDevicesAtHome(t *testing.T) {
	f := newFake()
	f.cmds = func(string, []string) probe.CmdResult { return probe.CmdResult{Stdout: routerSays(t, noaClients)} }
	rep, code := CollectHomeDevices(context.Background(), f, "/repo/asus")
	if code != 0 || rep.State != "ok" || len(rep.Points) != 2 || !rep.Points[0].IsMain || rep.Points[1].Name != "Hall" {
		t.Fatalf("%d %+v", code, rep)
	}
	want := []HomeDevice{
		{ID: "02:00:5e:00:53:01", Name: "Guest phone", Address: "192.0.2.41", Band: "5", Signal: ptr(-63), Point: "Upstairs", IsOn: true, HidesMaker: true},
		{ID: "00:00:5e:00:53:02", Maker: "Espressif", Address: "192.0.2.42", Band: "2.4", Signal: ptr(-59), Point: "Upstairs", IsOn: true},
		{ID: "00:00:5e:00:53:03", Name: "Hall iPad", Maker: "Apple", Address: "192.0.2.43", Band: "5", Signal: ptr(-51), Point: "Hall", IsOn: true},
		{ID: "00:00:5e:00:53:05", Name: "Studio mini", Maker: "Apple", Address: "192.0.2.10", Band: "cable", IsOn: true},
		{ID: "00:00:5e:00:53:04", Maker: "Sony", Address: "192.0.2.44"},
	}
	got, _ := json.Marshal(rep.Devices)
	if all, _ := json.Marshal(want); string(got) != string(all) {
		t.Errorf("got  %s\nwant %s", got, all)
	}
}

func ptr(n int) *int { return &n }

// An error names the reader, never a device, also when the text of the fault has one in it.
func TestAFaultOfTheRouterNamesNoDevice(t *testing.T) {
	for name, gather := range map[string]string{"fault": `raise KeyError("Private-Phone-Test 02:00:5e:00:53:99")`, "refused": `raise SystemExit("Private-Phone-Test")`, "no list": `return {"nodes": []}`} {
		f, asked := newFake(), 0
		f.cmds = func(string, []string) probe.CmdResult { asked++; return probe.CmdResult{Stdout: routerSays(t, gather)} }
		homeDevicesPause = 0
		rep, code := CollectHomeDevices(context.Background(), f, "/repo/asus")
		text, _ := json.Marshal(rep)
		if code != 2 || rep.State != "blind" || rep.Reason == "" || len(rep.Devices) != 0 || strings.Contains(string(text), "Private") || strings.Contains(string(text), "53:99") {
			t.Errorf("%s: %d %s", name, code, text)
		}
		if want := map[bool]int{true: 1, false: 2}[name == "refused"]; asked != want {
			t.Errorf("%s: asked %d times, want %d", name, asked, want)
		}
	}
	if rep, code := CollectHomeDevices(context.Background(), newFake(), ""); code != 0 || rep.State != "blind" || rep.Reason != config.NotSetUp {
		t.Errorf("without a router: %d %+v", code, rep)
	}
}

// What another machine may ask is in contract.json and in the fleet code. This is not in it.
func TestNoOtherMachineCanAskForTheDevices(t *testing.T) {
	files, _ := filepath.Glob("../fleet/*.go")
	for _, path := range append(files, "../../contract.json") {
		text, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(text), "home-devices") || strings.Contains(string(text), "HomeDevices") {
			t.Errorf("%s: %v", path, err)
		}
	}
	if len(files) == 0 {
		t.Error("the fleet code is not where this test looks")
	}
}

// The app is tested on this file, so its fields are those of the reader.
func TestTheSampleOfTheAppIsAnAnswerOfTheReader(t *testing.T) {
	for _, name := range []string{"home-devices", "home-devices-raw"} {
		text, err := os.ReadFile("../../app/Tests/MiniHostCoreTests/Fixtures/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var rep HomeDevicesReport
		d := json.NewDecoder(strings.NewReader(string(text)))
		d.DisallowUnknownFields()
		if err := d.Decode(&rep); err != nil || rep.State != "ok" || len(rep.Devices) == 0 {
			t.Errorf("%s: %v %+v", name, err, rep)
		}
	}
}
