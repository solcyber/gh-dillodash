package ui

import "sort"

// keysFor is barFor as [key, label] pairs (the tests read it).
func (m *Model) keysFor(view string) [][2]string {
	var out [][2]string
	for _, it := range m.barFor(view) {
		out = append(out, [2]string{it.key, it.label})
	}
	return out
}

// coreKeyIDs is every view:key the dashboard binds, the shape the
// workflow package reserves (workflow.CoreKeyIDs), so a test can keep
// the two lists equal.
func coreKeyIDs() []string {
	set := map[string]bool{}
	for i := range bindings {
		b := &bindings[i]
		for _, v := range b.Views {
			if v != ViewList && v != ViewDetail && v != "issue" && v != anyView {
				continue
			}
			for _, k := range b.Keys {
				if k.Rune != 0 && k.Rune != ' ' {
					set[v+":"+string(k.Rune)] = true
				}
			}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
