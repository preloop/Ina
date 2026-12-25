package review

import (
	"io/fs"
	"slices"
	"strings"

	"ina.sh/ina/internal/privacy"
)

// Locations are local examples for one finding. The finding supplies the follow-up.
type Locations struct {
	Reason string
	Paths  []string
	Total  int
}

const maxLocations = 8

func safePath(file string) bool {
	return fs.ValidPath(file) && file != "." && plain(file) &&
		!strings.ContainsAny(file, `\:`) && !strings.HasPrefix(file, "~/") &&
		!privacy.Sensitive(file)
}

// Keep only the first few examples in lexical order, regardless of walk order.
func (l *Locations) add(file string) {
	l.Total++
	if !safePath(file) {
		return
	}
	i, found := slices.BinarySearch(l.Paths, file)
	if found || i == maxLocations {
		return
	}
	l.Paths = slices.Insert(l.Paths, i, file)
	if len(l.Paths) > maxLocations {
		l.Paths = slices.Delete(l.Paths, maxLocations, len(l.Paths))
	}
}

func (p *project) locate(r *Record, id string, loc Locations) {
	if len(loc.Paths) == 0 || p.partial || p.missing[id] {
		return
	}
	if r.Private == nil {
		r.Private = make(map[string]Locations)
	}
	r.Private[id] = loc
}
