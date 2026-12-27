package found

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

// wanted are the types that say something about a machine, the best name first.
var wanted = []string{"_airplay", "_device-info", "_googlecast", "_smb", "_rfb", "_ssh", "_adisk", "_workstation", "_ipp", "_http", "_hap"}

type service struct {
	kind, name string
	txt        map[string]string
}

// key keeps a name in the store until it says its machine.
func (v service) key() string { return "name:" + v.kind + ":" + clean(v.name) }

// box is one machine with all that belongs to it.
type box struct {
	hosts, ips, macs, table []string // table: the addresses this Mac knows itself
	svcs                    []service
	own, gate               bool
	router                  gateway
	keys                    []string // the surest first, never empty
	id                      string
	first                   time.Time
	maybe                   bool // first is only a guess
	look                    string
	known, borrowed         bool // all keys are in the store; one of them is of another thing
	passing                 bool // its only key is its address, so it cannot be known again
}

// stored is the one ID that earlier runs gave to all names of the box, or nothing.
func (b *box) stored(seen map[string]Seen) (id string) {
	for i, k := range slices.Concat(b.macs, b.hosts) {
		if v := seen[k]; i == 0 || v.ID == id {
			id = v.ID
		} else {
			return ""
		}
	}
	return id
}

func share(a, b []string) bool {
	return slices.ContainsFunc(a, func(v string) bool { return slices.Contains(b, v) })
}

// fold makes one box of all that are the same.
func fold(in []*box, same func(a, b *box) bool) (out []*box) {
	for _, b := range in {
		kept := out[:0]
		for _, o := range out {
			if same(o, b) {
				o.hosts, o.ips = add(o.hosts, b.hosts...), add(o.ips, b.ips...)
				o.macs, o.table = add(o.macs, b.macs...), add(o.table, b.table...)
				o.svcs, o.own = append(o.svcs, b.svcs...), o.own || b.own
				if b.gate {
					o.gate, o.router = true, b.router
				}
				b = o
			} else {
				kept = append(kept, o)
			}
		}
		out = append(kept, b)
	}
	return out
}

// mine finds this Mac by its own addresses and its name: macOS can hide its hardware address.
func mine(names, table []*box, own []string, name string) []*box {
	for _, b := range names {
		b.own = slices.Contains(b.hosts, strings.ToLower(strings.TrimSpace(name))+".local")
	}
	if len(own) == 0 {
		return table
	}
	return append(table, &box{ips: slices.Clone(own), table: slices.Clone(own), own: true})
}

// join puts names, hardware addresses and the way out together. A name only claims
// its addresses, so it is checked against the table of this Mac first. It gives the
// names that claim too much, too.
func join(names, table []*box, gate gateway, seen map[string]Seen) (all []*box, liars []string) {
	if gate.ip != "" {
		table = append(table, &box{ips: []string{gate.ip}, table: []string{gate.ip}, gate: true, router: gate})
	}
	slices.SortFunc(names, func(a, b *box) int { return cmp.Or(slices.Compare(a.hosts, b.hosts), slices.Compare(a.ips, b.ips)) })
	names = fold(names, func(a, b *box) bool { return share(a.hosts, b.hosts) })
	table = fold(table, func(a, b *box) bool { return share(a.ips, b.ips) || a.own && b.own })
	named := slices.ContainsFunc(names, func(b *box) bool { return b.own })
	another := func(b *box) bool { // it has an address of this Mac, but another name
		return named && !b.own && slices.ContainsFunc(table, func(t *box) bool { return t.own && share(t.ips, b.ips) })
	}

	cards := func(b *box) (list []string, special bool) {
		for _, t := range table {
			if share(t.ips, b.ips) {
				list, special = add(list, slices.Concat(t.macs, t.ips)[0]), special || t.own || t.gate
			}
		}
		return list, special
	}
	claims := map[string]int{}
	for _, b := range names {
		list, _ := cards(b)
		for _, c := range list {
			claims[c]++
		}
	}
	for _, b := range names {
		// Cable and Wi-Fi are two cards of one machine. More, or a second card that is
		// this Mac, the router or claimed by another name, is not believed.
		list, special := cards(b)
		if another(b) || len(list) > 2 || len(list) == 2 && (special || claims[list[0]]+claims[list[1]] > 2) {
			liars = append(liars, b.hosts[0])
			for _, t := range table {
				b.ips = slices.DeleteFunc(b.ips, func(ip string) bool { return slices.Contains(t.ips, ip) })
			}
		}
	}
	// Two names that share only an address that this Mac does not know stay two:
	// each Docker gives itself the same one.
	all = fold(append(names, table...), func(a, b *box) bool { return share(a.ips, b.table) || share(a.table, b.ips) || a.own && b.own })
	// For a Mac that sleeps another one answers, with its own hardware address. So
	// two names with one hardware address stay two machines.
	all = fold(all, func(a, b *box) bool { return share(a.macs, b.macs) && (len(a.hosts) == 0 || len(b.hosts) == 0) })
	// A name without an address belongs to the hardware that it had in earlier runs.
	all = fold(all, func(a, b *box) bool {
		id := a.stored(seen)
		return id != "" && id == b.stored(seen) && (len(a.ips) == 0 || len(b.ips) == 0)
	})
	all = fold(all, twice)
	owners := map[string]int{}
	for _, b := range all {
		for _, m := range b.macs {
			owners[m]++
		}
	}
	gateNamed := false
	for k, v := range seen {
		gateNamed = gateNamed || k != GateKey && v.ID == seen[GateKey].ID
	}
	for _, b := range all {
		slices.Sort(b.hosts)
		slices.Sort(b.macs)
		slices.Sort(b.ips)
		macs := func(madeUp bool) []string {
			return slices.DeleteFunc(slices.Clone(b.macs), func(m string) bool { return owners[m] > 1 || private(m) != madeUp })
		}
		// A router that was only known as the way out is the one with the new keys.
		b.keys = slices.Concat(macs(false), b.hosts)
		if len(b.keys) > 0 { // a made up address helps to know it again, but never makes an ID
			b.keys = append(b.keys, macs(true)...)
		}
		if none := len(b.keys) == 0; b.gate && (none || !gateNamed) {
			b.keys = append(b.keys, GateKey)
		} else if none && b.own {
			b.keys = []string{"this"}
		} else if none {
			b.keys, b.passing = b.ips[:1:1], true
		}
		slices.SortFunc(b.svcs, func(x, y service) int {
			return cmp.Or(slices.Index(wanted, x.kind)-slices.Index(wanted, y.kind), strings.Compare(x.name, y.name))
		})
	}
	slices.SortFunc(all, func(a, b *box) int { return slices.Compare(a.keys, b.keys) })
	return all, liars
}

// twice says if one device answers with two host names, as a TV does for Google Cast and for AirPlay: one name of its
// own, and one address or one maker. Two TVs of one maker with the name of the factory offer the same, so they stay two.
// So do two with another hardware address each, also when that is one TV on cable and on Wi-Fi.
func twice(a, b *box) bool {
	facts := func(b *box) (names, offers, makers []string) {
		for _, v := range b.svcs {
			offers = add(offers, v.kind)
			if name := strings.ToLower(v.called()); name != "" && v.txt["md"] != "Google Cast Group" {
				names = add(names, name)
			}
			if made := strings.ToLower(v.made()); made != "" {
				makers = add(makers, made)
			}
		}
		for _, m := range b.macs {
			if made := strings.ToLower(maker(m)); made != "" {
				makers = add(makers, made)
			}
		}
		return names, offers, makers
	}
	names, offers, makers := facts(a)
	names2, offers2, makers2 := facts(b)
	if a.own || b.own || a.gate || b.gate || share(slices.Concat(offers, offers2), computers) || !share(names, names2) {
		return false
	}
	if len(a.macs) > 0 && len(b.macs) > 0 && !share(a.macs, b.macs) {
		return false
	}
	return share(a.ips, b.ips) || share(makers, makers2) && !share(offers, offers2)
}

var (
	computers = []string{"_smb", "_rfb", "_ssh", "_workstation"}
	saysTV    = regexp.MustCompile(`(?i)(^|[^a-z]|smart|apple|android|google|hd)tv([^a-z]|$)`)

	macModel = regexp.MustCompile(`^(iMac|iMacPro|Mac|MacBook|MacBookAir|MacBookPro|Macmini|MacPro)\d+,\d+$`)
	nasModel = regexp.MustCompile(`^(DS|RS|FS|SA)\d`)
	hapKinds = map[string]string{"2": "hub", "17": "camera", "18": "camera", "24": "tv", "31": "tv"} // 9 is a thermostat
	factory  = []string{"debian", "fedora", "linux", "localhost", "raspberrypi", "ubuntu"}           // names nobody gave
)

// called is the name that a service tells, empty for one that nobody gave.
func (v service) called() string {
	name := cmp.Or(v.txt["fn"], clean(v.name))
	if slices.Contains(factory, strings.ToLower(name)) {
		return ""
	}
	return name
}

func (v service) made() string { return v.txt["manufacturer"] + v.txt["vendor"] }

// says gives the kind and the model that a service tells about its machine.
func (v service) says() (kind, model string) {
	model = v.txt["model"] + v.txt["md"] + v.txt["ty"]
	switch ca, ci := v.txt["ca"], v.txt["ci"]; {
	case v.kind == "_ipp":
		kind = "printer"
	case v.kind == "_hap" && ci != "":
		kind = cmp.Or(hapKinds[ci], "smart_home")
	case v.kind == "_googlecast" && ca != "": // an odd number has a picture
		kind = "speaker"
		if strings.ContainsAny(ca[len(ca)-1:], "13579") {
			kind = "tv"
		}
	case v.kind == "_http" && v.txt["vendor"] == "Synology" && nasModel.MatchString(model):
		kind = "nas"
	case macModel.MatchString(model):
		kind = "computer"
	case strings.HasPrefix(model, "AppleTV"):
		kind = "tv"
	case strings.HasPrefix(model, "AudioAccessory"):
		kind = "speaker"
	}
	return kind, model
}

func (b *box) thing(at time.Time) things.Thing {
	t := things.Thing{ID: b.id}
	put := func(name string, v any, sure things.Sure, source string, age time.Duration) {
		if v != "" {
			t.Facts = append(t.Facts, things.Fact{Name: name, Value: things.Val(v), Sure: sure, Source: source, At: at, MaxAge: age})
		}
	}
	said, from := map[string]string{}, map[string]string{} // the first one that says it wins
	hear := func(source, kind, name, model, made string) {
		for k, v := range map[string]string{"kind": kind, "name": name, "model": model, "maker": made} {
			if said[k] == "" && v != "" {
				said[k], from[k] = v, source
			}
		}
	}
	if b.router.known {
		hear("UPnP description of the router", "router", b.router.Name, b.router.Model, b.router.Maker)
	}
	var offers []string
	for _, v := range b.svcs {
		offers = add(offers, v.kind[1:])
	}
	computer := slices.ContainsFunc(b.svcs, func(v service) bool { return slices.Contains(computers, v.kind) })
	for _, v := range b.svcs {
		kind, model := v.says()
		// A computer can share a printer or a smart home, and speakers can be a group:
		// that is not what the machine is. What a router offers never says what it is.
		if b.gate {
			kind = ""
		}
		if (computer || b.gate) && (v.kind == "_ipp" || v.kind == "_hap") || model == "Google Cast Group" {
			continue
		}
		hear("dns-sd -L "+v.kind+"._tcp", kind, v.called(), model, v.made())
	}
	if said["kind"] == "" || said["kind"] == "smart_home" {
		for _, k := range []string{"maker", "model"} {
			if !b.gate && saysTV.MatchString(said[k]) {
				said["kind"], from["kind"] = "tv", from[k]
			}
		}
	}
	for _, k := range []string{"kind", "name", "model", "maker"} {
		put(k, said[k], things.Said, from[k], whatAge)
	}
	const looked = "dns-sd, arp -an"
	switch t.Kind, t.Name = said["kind"], said["name"]; {
	case t.Kind != "":
		put("known", true, things.Said, from["kind"], whatAge)
	case b.gate: // the way out is read, but it did not say what it is
		t.Kind = "router"
		put("kind", t.Kind, things.Read, "route -n get default", whatAge)
	default:
		t.Kind = "machine"
		put("kind", t.Kind, things.Guess, looked, whatAge)
	}
	if t.Name == "" {
		switch t.Name = "Something new"; {
		case b.own:
			t.Name = "This Mac"
		case b.gate:
			t.Name = "The router"
		case slices.Contains(offers, "workstation"):
			t.Name = "A Linux computer"
		}
		put("name", t.Name, things.Guess, looked, whatAge)
	}
	for i := 0; said["maker"] == "" && i < len(b.macs); i++ {
		said["maker"] = maker(b.macs[i])
		put("maker", said["maker"], things.Guess, "first half of the hardware address", whatAge)
	}
	if b.own {
		put("this_mac", true, things.Read, "addresses and name of this Mac", whatAge)
	}
	put("host_name", strings.Join(b.hosts, ", "), things.Said, "dns-sd -L", whatAge)
	put("services", strings.Join(offers, ", "), things.Said, "dns-sd -B", thereAge)
	sure, source := things.Said, "dns-sd -G"
	if len(b.table) == len(b.ips) {
		sure, source = things.Read, "arp -an, route -n get default"
	}
	put("address", strings.Join(b.ips, ", "), sure, source, thereAge)
	if !b.first.IsZero() {
		put("first_seen", b.first, map[bool]things.Sure{true: things.Guess, false: things.Read}[b.maybe], "earlier runs of Mini Host", 0)
		t.Facts[len(t.Facts)-1].Look = b.look
	}
	return t
}
