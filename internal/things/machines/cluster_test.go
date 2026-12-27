package machines

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/things"
)

func TestCluster(t *testing.T) {
	defer func(old config.ThingsSpec) { home.Things = old }(home.Things)
	files := []string{"air", saved("air", "up", "", last, last, answer(rows)), "build", saved("build", "up", "", last, last, answer(runner))}
	read := func(clusters string) (res things.Result, on map[string]string) {
		home.Things = config.ThingsSpec{}
		if err := json.Unmarshal([]byte(`{"cluster":[`+clusters+`]}`), &home.Things); err != nil {
			t.Fatal(err)
		}
		on, res = map[string]string{}, look(t, t.TempDir(), files...)
		for _, th := range res.Things {
			if th.On != "" {
				on[th.ID] = th.On
			}
		}
		return res, on
	}

	res, on := read(`{"name":"Lab cluster","machines":["air","build"],"agree":2}`)
	i := slices.IndexFunc(res.Things, func(th things.Thing) bool { return th.ID == "cluster:Lab cluster" })
	if i < 0 || res.Things[i].Kind != "cluster" || say(res, "cluster:Lab cluster") != "agree=2" || res.Things[i].Facts[0].Sure != things.Told {
		t.Fatalf("the cluster: %+v", res.Things)
	}
	if len(on) != 2 || on[air] != "cluster:Lab cluster" || on[build] != "cluster:Lab cluster" {
		t.Errorf("its machines: %v", on)
	}
	if res, _ = read(`{"name":"Lab cluster","machines":["air","build"]}`); say(res, "cluster:Lab cluster") != "" {
		t.Error("nobody said how many have to agree, so no number may stand there")
	}

	// What cannot be is told, and the rest stays.
	res, on = read(`{"name":"One","machines":["air","nobody","mini"],"agree":9},{"name":"Two","machines":["air"]},{"name":"One","machines":["build"]},{"machines":["build"]}`)
	if len(on) != 1 || on[air] != "cluster:One" || say(res, "cluster:One") != "" {
		t.Errorf("a machine stands in one cluster: %v", on)
	}
	for _, want := range []string{"nobody", "mini", "air stands in it twice or in another", "9", "One", "no name", "Two"} {
		if !strings.Contains(gaps(res), want) {
			t.Errorf("no gap says %q:\n%s", want, gaps(res))
		}
	}
	if slices.ContainsFunc(res.Things, func(th things.Thing) bool { return th.ID == "cluster:Two" }) {
		t.Error("a cluster without a machine is not drawn")
	}
}
