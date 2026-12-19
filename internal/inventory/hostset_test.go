package inventory

import (
	"strconv"
	"strings"
	"testing"
)

func set(t *testing.T, n int) (*Inventory, HostSet) {
	t.Helper()
	b := NewBuilder()
	for i := range n {
		if err := b.AddHost(Spec{Name: "h" + string(rune('a'+i))}); err != nil {
			t.Fatal(err)
		}
	}
	inv, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	return inv, inv.All()
}

func TestSetOps(t *testing.T) {
	inv, all := set(t, 5)
	ab, _ := inv.Select("host:ha or host:hb")
	bc, _ := inv.Select("host:hb or host:hc")
	if names(ab.Union(bc)) != "ha hb hc" || names(bc.Union(ab)) != "ha hb hc" {
		t.Errorf("union %s", names(ab.Union(bc)))
	}
	if names(ab.Intersect(bc)) != "hb" || names(all.Minus(ab)) != "hc hd he" {
		t.Error("intersect or minus")
	}
	if !ab.Contains(inv.Host("ha")) || ab.Contains(inv.Host("hc")) || ab.Contains(nil) {
		t.Error("contains")
	}
	odd := all.Filter(func(h *Host) bool { return strings.ContainsAny(h.Name, "ace") })
	if names(odd) != "ha hc he" {
		t.Errorf("filter %s", names(odd))
	}
	rev := all.Sorted(func(a, b *Host) int { return strings.Compare(b.Name, a.Name) })
	if names(rev) != "he hd hc hb ha" || names(all) != "ha hb hc hd he" {
		t.Errorf("sorted %s, original %s", names(rev), names(all))
	}
	if NewHostSet(inv.Host("hc"), inv.Host("ha"), inv.Host("hc"), nil).Len() != 2 {
		t.Error("NewHostSet does not dedupe")
	}
	if names(NewHostSet(inv.Host("hc"), inv.Host("ha"))) != "ha hc" {
		t.Error("NewHostSet is not in inventory order")
	}
}

// hosts made at run time follow the inventory, in creation order
func TestRuntimeHosts(t *testing.T) {
	inv, all := set(t, 2)
	x, err := inv.NewHost(Spec{Name: "web-new-1", Address: "10.0.9.1"})
	if err != nil {
		t.Fatal(err)
	}
	y, _ := inv.NewHost(Spec{Name: "web-new-0"})
	s := NewHostSet(y, x).Union(all)
	if names(s) != "ha hb web-new-1 web-new-0" {
		t.Errorf("%s", names(s))
	}
	if !x.Runtime || inv.All().Contains(x) || inv.Host("web-new-1") != nil {
		t.Error("a runtime host joined the inventory")
	}
	if _, err := inv.NewHost(Spec{Name: "bad name"}); err == nil {
		t.Error("a bad runtime host was accepted")
	}
	if _, err := inv.NewHost(Spec{Name: "ha"}); err == nil {
		t.Error("a runtime host may not reuse an inventory name")
	}
}

func TestBatches(t *testing.T) {
	_, all := set(t, 10)
	for _, c := range []struct {
		sizes []Size
		want  string
	}{
		{[]Size{{Count: 3}}, "3 3 3 1"},
		{[]Size{{Percent: 25}}, "3 3 3 1"},
		{[]Size{{Count: 1}, {Percent: 25}}, "1 3 3 3"},
		{[]Size{{Count: 1}, {Count: 2}, {Percent: 100}}, "1 2 7"},
		{[]Size{{Percent: 1}}, "1 1 1 1 1 1 1 1 1 1"},
		{[]Size{{Count: 50}}, "10"},
		{nil, "10"},
	} {
		batches, err := all.Batches(c.sizes...)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		total := 0
		for _, b := range batches {
			got = append(got, strconv.Itoa(b.Len()))
			total += b.Len()
		}
		if strings.Join(got, " ") != c.want || total != 10 {
			t.Errorf("%v: %v", c.sizes, got)
		}
	}
	if b, _ := NewHostSet().Batches(Size{Count: 2}); len(b) != 0 {
		t.Error("an empty set has batches")
	}
	for _, bad := range []Size{{}, {Count: -1}, {Percent: 101}, {Count: 1, Percent: 10}} {
		if _, err := all.Batches(bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
