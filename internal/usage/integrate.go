package usage

import (
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
)

// At each transition a cluster accrues one shared hour per elapsed hour,
// divided equally among the previews holding resources at that instant.
// Recording the accumulated share at entry lets a preview leave in O(1)
// without visiting all other previews each time concurrency changes.
type pool struct {
	at         time.Time
	occupied   int
	shareHours float64
}

func (p *pool) advance(to time.Time) {
	if p.occupied > 0 {
		p.shareHours += to.Sub(p.at).Hours() / float64(p.occupied)
	}
	p.at = to
}

type segment struct {
	sample     Sample
	shareStart float64
}

func (s segment) occupied() bool { return s.sample.Resources != (config.Allocation{}) }

func integrate(events []Sample, from, to time.Time, r Rates) map[string]*Line {
	lines := map[string]*Line{}
	open := map[string]segment{}
	pools := map[string]*pool{}
	for _, s := range events {
		if s.At.After(to) {
			break
		}
		at := s.At
		if at.Before(from) {
			at = from
		}
		id := s.EnvironmentID
		p := pools[s.ClusterID]
		if p == nil {
			p = &pool{at: at}
			pools[s.ClusterID] = p
		}
		p.advance(at)
		if prior, ok := open[id]; ok {
			prior.charge(lines[id], p, at, r)
			if prior.occupied() {
				p.occupied--
			}
			delete(open, id)
		}
		if s.State == Released {
			if !s.At.After(from) {
				delete(lines, id)
			} else if l := lines[id]; l != nil {
				l.State = Released
				l.Allocation = config.Allocation{}
			}
			continue
		}
		if lines[id] == nil {
			lines[id] = &Line{Identity: s.Identity}
		}
		lines[id].Allocation = s.Resources
		lines[id].State = s.State
		s.At = at
		current := segment{sample: s, shareStart: p.shareHours}
		if current.occupied() {
			p.occupied++
		}
		open[id] = current
	}
	for _, p := range pools {
		p.advance(to)
	}
	for id, current := range open {
		p := pools[current.sample.ClusterID]
		current.charge(lines[id], p, to, r)
		if current.occupied() {
			lines[id].HourlyUSD = price(current.sample.Resources, 1, 1/float64(p.occupied), r).EstimatedUSD
		}
	}
	return lines
}
func (s segment) charge(line *Line, p *pool, at time.Time, r Rates) {
	hours := at.Sub(s.sample.At).Hours()
	if hours <= 0 {
		return
	}
	shared := 0.0
	if s.occupied() {
		shared = p.shareHours - s.shareStart
	}
	t := price(s.sample.Resources, hours, shared, r)
	switch s.sample.State {
	case Running:
		t.RunningHours = hours
	case Sleeping:
		t.SleepingHours = hours
	case Unknown:
		t.UnknownHours = hours
	}
	line.add(t)
}
func price(a config.Allocation, hours, share float64, r Rates) Totals {
	t := Totals{CPUCoreHours: float64(a.CPUMilli) * hours / 1000, MemoryGiBHours: float64(a.MemoryMi) * hours / 1024, StorageGiBHours: float64(a.StorageMi) * hours / 1024}
	t.ComputeUSD = (t.CPUCoreHours*float64(r.CPU) + t.MemoryGiBHours*float64(r.Memory)) / 1e6
	t.StorageUSD = t.StorageGiBHours * float64(r.Storage) / 1e6
	t.ClusterUSD = share * float64(r.Cluster) / 1e6
	t.NodesUSD = share * float64(r.Nodes) / 1e6
	t.EstimatedUSD = t.ComputeUSD + t.StorageUSD + t.ClusterUSD + t.NodesUSD
	return t
}
