// Package inventory is the engine's model of the hosts it acts on (spec §5):
// hosts, groups and their variables, merged by one explicit rule at build
// time, then frozen. Programs select from it with an expression language and
// combine selections as HostSets; a --limit narrows every selection.
package inventory

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sync/atomic"

	"github.com/dihedron/quarterback/internal/secret"
)

// DefaultPort is the SSH port of a host that names none.
const DefaultPort = 22

var (
	namePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,252}$`)
	identPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
)

// Spec describes a host to add.
type Spec struct {
	Name    string
	Address string // defaults to Name
	Port    int    // defaults to DefaultPort
	User    string
	Become  string // privilege escalation: "", "sudo" or "doas"
	Groups  []string
	Vars    map[string]any
}

// Host is one target. Its fields and Vars are read-only once built.
type Host struct {
	Name    string
	Address string
	Port    int
	User    string
	Become  string
	Groups  []string
	Vars    map[string]any
	// Runtime is true for a host made by the program (spec §5), not loaded
	// from the inventory.
	Runtime bool

	origins map[string]string
	ord     uint64 // position: inventory hosts first, then runtime hosts
}

// Origin says where a variable of the host came from: "host <name>" or
// "group <name>"; empty if the host has no such variable.
func (h *Host) Origin(key string) string { return h.origins[key] }

type group struct {
	name string
	vars map[string]any
}

// Builder assembles an inventory; it is not safe for concurrent use.
type Builder struct {
	groups map[string]*group
	order  []string
	hosts  []*hostSpec
	names  map[string]bool
}

type hostSpec struct {
	Spec
	vars map[string]any
}

// NewBuilder returns an empty builder.
func NewBuilder() *Builder {
	return &Builder{groups: map[string]*group{}, names: map[string]bool{}}
}

// AddGroup declares a group and its variables.
func (b *Builder) AddGroup(name string, vars map[string]any) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("inventory: invalid group name %q", name)
	}
	if b.groups[name] != nil {
		return fmt.Errorf("inventory: group %q declared twice", name)
	}
	v, err := normalizeVars(vars)
	if err != nil {
		return fmt.Errorf("inventory: group %s: %w", name, err)
	}
	b.groups[name] = &group{name: name, vars: v}
	b.order = append(b.order, name)
	return nil
}

// AddHost declares a host. Its groups may be declared before or after it;
// Build checks that they all exist.
func (b *Builder) AddHost(s Spec) error {
	if err := check(s); err != nil {
		return err
	}
	if b.names[s.Name] {
		return fmt.Errorf("inventory: host %q declared twice", s.Name)
	}
	v, err := normalizeVars(s.Vars)
	if err != nil {
		return fmt.Errorf("inventory: host %s: %w", s.Name, err)
	}
	b.names[s.Name] = true
	b.hosts = append(b.hosts, &hostSpec{Spec: s, vars: v})
	return nil
}

func check(s Spec) error {
	if !namePattern.MatchString(s.Name) {
		return fmt.Errorf("inventory: invalid host name %q", s.Name)
	}
	if s.Port < 0 || s.Port > 65535 {
		return fmt.Errorf("inventory: host %s: invalid port %d", s.Name, s.Port)
	}
	switch s.Become {
	case "", "sudo", "doas":
	default:
		return fmt.Errorf("inventory: host %s: become must be sudo or doas, not %q", s.Name, s.Become)
	}
	seen := map[string]bool{}
	for _, g := range s.Groups {
		if seen[g] {
			return fmt.Errorf("inventory: host %s is in group %q twice", s.Name, g)
		}
		seen[g] = true
	}
	return nil
}

// Build merges the variables of every host (its groups' first, then its
// own, which override them) and freezes the result. Two groups of one host
// that give a key different values are an error naming both, unless the
// host sets the key itself: there is no precedence between groups. Every
// problem is reported, not only the first.
func (b *Builder) Build() (*Inventory, error) {
	var errs []error
	inv := &Inventory{byName: map[string]*Host{}, groups: map[string][]*Host{}, order: slices.Clone(b.order), next: &atomic.Uint64{}}
	var ord uint64
	for _, s := range b.hosts {
		h := &Host{
			Name: s.Name, Address: s.Address, Port: s.Port, User: s.User, Become: s.Become,
			Groups: slices.Clone(s.Groups), Vars: map[string]any{}, origins: map[string]string{}, ord: ord,
		}
		if h.Address == "" {
			h.Address = h.Name
		}
		if h.Port == 0 {
			h.Port = DefaultPort
		}
		for _, gname := range s.Groups {
			g := b.groups[gname]
			if g == nil {
				errs = append(errs, fmt.Errorf("inventory: host %s: unknown group %q", s.Name, gname))
				continue
			}
			for _, k := range sortedKeys(g.vars) {
				v := g.vars[k]
				if _, own := s.vars[k]; own {
					continue // the host sets it: no ambiguity between its groups
				}
				if prev, ok := h.Vars[k]; ok && !reflect.DeepEqual(prev, v) {
					errs = append(errs, fmt.Errorf("inventory: host %s: %q is %s in %s and %s in group %s", s.Name, k, show(prev), h.origins[k], show(v), gname))
					continue
				}
				if _, ok := h.Vars[k]; !ok {
					h.Vars[k], h.origins[k] = v, "group "+gname
				}
			}
			inv.groups[gname] = append(inv.groups[gname], h)
		}
		for k, v := range s.vars {
			h.Vars[k], h.origins[k] = v, "host "+s.Name
		}
		inv.hosts = append(inv.hosts, h)
		inv.byName[h.Name] = h
		ord++
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	inv.next.Store(1 << 32)
	return inv, nil
}

func show(v any) string {
	if s, ok := v.(string); ok {
		return fmt.Sprintf("%q", s)
	}
	return fmt.Sprintf("%v", v)
}

// Inventory is a frozen set of hosts and groups, possibly limited.
type Inventory struct {
	hosts  []*Host
	byName map[string]*Host
	groups map[string][]*Host
	order  []string
	next   *atomic.Uint64 // positions of runtime hosts, shared by limited copies

	limited   bool
	limit     HostSet
	limitExpr string
}

// Host finds a host by name, whatever the limit; nil if there is none.
func (inv *Inventory) Host(name string) *Host { return inv.byName[name] }

// Groups are the group names, in declaration order.
func (inv *Inventory) Groups() []string { return slices.Clone(inv.order) }

// All is every host within the limit.
func (inv *Inventory) All() HostSet { return inv.within(NewHostSet(inv.hosts...)) }

// Group is the members of a group within the limit; empty if it does not exist.
func (inv *Inventory) Group(name string) HostSet { return inv.within(NewHostSet(inv.groups[name]...)) }

// Select evaluates a selection expression within the limit.
func (inv *Inventory) Select(expr string) (HostSet, error) {
	e, err := Parse(expr)
	if err != nil {
		return HostSet{}, err
	}
	return inv.All().Filter(e.Match), nil
}

// Limit returns the inventory with every selection narrowed to expr (the
// CLI's --limit); limits compose.
func (inv *Inventory) Limit(expr string) (*Inventory, error) {
	sel, err := inv.Select(expr)
	if err != nil {
		return nil, fmt.Errorf("--limit: %w", err)
	}
	out := *inv
	out.limited, out.limit = true, sel
	out.limitExpr = expr
	if inv.limitExpr != "" {
		out.limitExpr = "(" + inv.limitExpr + ") and (" + expr + ")"
	}
	return &out, nil
}

// LimitExpr is the limit in force, for the run header; empty if none.
func (inv *Inventory) LimitExpr() string { return inv.limitExpr }

func (inv *Inventory) within(s HostSet) HostSet {
	if !inv.limited {
		return s
	}
	return s.Intersect(inv.limit)
}

// NewHost makes a host at run time (spec §5): an ordinary value, not added
// to the inventory, placed after every inventory host in HostSets. Its
// groups are labels only: no group variables are merged into it.
func (inv *Inventory) NewHost(s Spec) (*Host, error) {
	if err := check(s); err != nil {
		return nil, err
	}
	if inv.byName[s.Name] != nil {
		return nil, fmt.Errorf("inventory: host %q already exists in the inventory", s.Name)
	}
	v, err := normalizeVars(s.Vars)
	if err != nil {
		return nil, fmt.Errorf("inventory: host %s: %w", s.Name, err)
	}
	h := &Host{Name: s.Name, Address: s.Address, Port: s.Port, User: s.User, Become: s.Become,
		Groups: slices.Clone(s.Groups), Vars: v, Runtime: true, origins: map[string]string{}, ord: inv.next.Add(1)}
	if h.Address == "" {
		h.Address = h.Name
	}
	if h.Port == 0 {
		h.Port = DefaultPort
	}
	for k := range v {
		h.origins[k] = "host " + s.Name
	}
	return h, nil
}

// normalizeVars checks names and copies values into the types the engine
// uses: string, bool, int64, float64, []any and map[string]any.
func normalizeVars(vars map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(vars))
	for k, v := range vars {
		if !identPattern.MatchString(k) {
			return nil, fmt.Errorf("invalid variable name %q", k)
		}
		n, err := normalize(v)
		if err != nil {
			return nil, fmt.Errorf("variable %s: %w", k, err)
		}
		out[k] = n
	}
	return out, nil
}

func normalize(v any) (any, error) {
	switch x := v.(type) {
	case nil, string, bool, int64, float64, secret.Ref:
		return x, nil
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case float32:
		return float64(x), nil
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			n, err := normalize(e)
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	case map[string]string:
		out := make(map[string]any, len(x))
		for k, s := range x {
			out[k] = s
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			n, err := normalize(e)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported value of type %T", v)
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Var is a host variable with where it came from.
type Var struct {
	Value  any    `json:"value"`
	Origin string `json:"origin"`
}

// HostView is a host as "inventory show" and the run record present it.
type HostView struct {
	Name    string         `json:"name"`
	Address string         `json:"address,omitempty"`
	Port    int            `json:"port"`
	User    string         `json:"user,omitempty"`
	Become  string         `json:"become,omitempty"`
	Groups  []string       `json:"groups"`
	Vars    map[string]Var `json:"vars"`
}

// Describe returns the hosts within the limit, in inventory order, with
// their merged variables and the origin of each.
func (inv *Inventory) Describe() []HostView {
	var out []HostView
	for _, h := range inv.All().Hosts() {
		v := HostView{Name: h.Name, Address: h.Address, Port: h.Port, User: h.User, Become: h.Become,
			Groups: append([]string{}, h.Groups...), Vars: map[string]Var{}}
		for k, val := range h.Vars {
			v.Vars[k] = Var{Value: val, Origin: h.Origin(k)}
		}
		out = append(out, v)
	}
	return out
}
