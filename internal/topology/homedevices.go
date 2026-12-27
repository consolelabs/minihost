package topology

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// HomeDevicesReport is the answer of `minihost home-devices --json`: names and addresses of the devices of a home.
// It is only for the person at this Mac. Nothing here writes it to a file, and no other command has a part of it.
type HomeDevicesReport struct {
	SchemaVersion int          `json:"schema_version"`
	At            string       `json:"at"`
	State         string       `json:"state"` // ok or blind
	Reason        string       `json:"reason,omitempty"`
	Points        []HomePoint  `json:"points"`
	Devices       []HomeDevice `json:"devices"`
}

// HomePoint is the router or a Wi-Fi point.
type HomePoint struct {
	Name   string `json:"name"`
	IsMain bool   `json:"is_main"`
}

// HomeDevice is one device that the router knows.
type HomeDevice struct {
	ID         string `json:"id"` // its hardware address
	Name       string `json:"name,omitempty"`
	Maker      string `json:"maker,omitempty"`
	Address    string `json:"address,omitempty"`
	Band       string `json:"band,omitempty"` // 2.4, 5, 6 or cable
	Signal     *int   `json:"signal_dbm,omitempty"`
	Point      string `json:"point,omitempty"`
	IsOn       bool   `json:"is_on"`
	HidesMaker bool   `json:"hides_maker,omitempty"` // it made its hardware address up, as phones do
}

// The text of a fault can hold a page of the router, so only its kind goes on.
const homeDevicesPy = `import json
from asus_mesh import cli
try:
    out = cli.gather_clients()
except (SystemExit, Exception) as e:
    out = {"fault": type(e).__name__, "final": isinstance(e, SystemExit)}
print(json.dumps(out))
`

// The router lets one login read at a time and gives the other an empty page.
var homeDevicesPause = 3 * time.Second

// CollectHomeDevices asks the router once, and a second time after a bad page.
func CollectHomeDevices(ctx context.Context, r probe.CmdRunner, module string) (HomeDevicesReport, int) {
	if module == "" {
		return blindDevices(config.NotSetUp), 0
	}
	rep, isFinal := readHomeDevices(ctx, r, module)
	if rep.State != "ok" && !isFinal {
		select {
		case <-ctx.Done():
		case <-time.After(homeDevicesPause):
			rep, _ = readHomeDevices(ctx, r, module)
		}
	}
	return rep, map[bool]int{true: 0, false: 2}[rep.State == "ok"]
}

func blindDevices(why string) HomeDevicesReport {
	return HomeDevicesReport{SchemaVersion: 1, At: time.Now().UTC().Format(time.RFC3339), State: "blind", Reason: why, Points: []HomePoint{}, Devices: []HomeDevice{}}
}

func readHomeDevices(ctx context.Context, r probe.CmdRunner, module string) (HomeDevicesReport, bool) {
	res := r.Run(ctx, "/usr/bin/env", "PYTHONPATH="+module, "/usr/bin/python3", "-c", homeDevicesPy)
	type client struct{ MAC, Name, Vendor, IP, RSSI, Band any }
	var doc struct {
		Fault string `json:"fault"`
		Final bool   `json:"final"`
		Nodes []struct {
			Alias, Level string
			Clients      []client
		} `json:"nodes"`
		Offline []client `json:"offline"`
		Wired   []client `json:"wired"` // on, and at no Wi-Fi point
	}
	i := strings.IndexByte(res.Stdout, '{')
	switch {
	case ctx.Err() != nil:
		return blindDevices("the router gave no answer in time"), true
	case res.Err != nil || i < 0 || json.Unmarshal([]byte(res.Stdout[max(i, 0):]), &doc) != nil:
		return blindDevices("the router reader gave no answer"), false
	case doc.Final:
		return blindDevices("the router refused the login"), true
	case doc.Fault != "":
		return blindDevices("the router gave a page that cannot be read (" + doc.Fault + ")"), false
	case len(doc.Nodes) == 0:
		return blindDevices("the router gave an empty page"), false
	}
	rep := blindDevices("")
	rep.State = "ok"
	seen := map[string]bool{}
	add := func(c client, point string, isOn bool) {
		id := strings.ToLower(word(c.MAC))
		if len(id) != 17 || seen[id] {
			return
		}
		seen[id] = true
		d := HomeDevice{ID: id, Name: word(c.Name), Maker: word(c.Vendor), Address: word(c.IP), Point: point, IsOn: isOn, HidesMaker: strings.ContainsRune("26ae", rune(id[1]))}
		if d.Name == "?" || strings.EqualFold(d.Name, id) {
			d.Name = ""
		}
		if n, err := strconv.Atoi(word(c.RSSI)); err == nil && n < 0 {
			d.Signal = &n
		}
		switch band := strings.ToLower(word(c.Band)); {
		case strings.HasPrefix(band, "2"):
			d.Band = "2.4"
		case strings.HasPrefix(band, "5"):
			d.Band = "5"
		case strings.HasPrefix(band, "6"):
			d.Band = "6"
		case strings.Contains(band, "wired"):
			d.Band = "cable"
		}
		rep.Devices = append(rep.Devices, d)
	}
	for _, n := range doc.Nodes {
		rep.Points = append(rep.Points, HomePoint{Name: n.Alias, IsMain: n.Level == "0"})
		for _, c := range n.Clients {
			add(c, n.Alias, true)
		}
	}
	for _, c := range doc.Wired {
		c.Band = "wired"
		add(c, "", true)
	}
	for _, c := range doc.Offline {
		add(c, "", false)
	}
	return rep, false
}

// word is what the router gave, as text. It mixes numbers and texts.
func word(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// Print says how many there are, never which.
func (rep HomeDevicesReport) Print(w io.Writer) {
	if rep.State != "ok" {
		fmt.Fprintf(w, "The devices at home were not read: %s\n", rep.Reason)
		return
	}
	on := 0
	for _, d := range rep.Devices {
		if d.IsOn {
			on++
		}
	}
	fmt.Fprintf(w, "%d devices on %d Wi-Fi points now, %d more seen before. --json gives their names.\n", on, len(rep.Points), len(rep.Devices)-on)
}
