package config

// Allocation is a steady-state reservation. It excludes short-lived Jobs,
// container limits, egress, actual utilisation and provider-specific discounts.
type Allocation struct {
	CPUMilli  int `json:"cpuMilli"`
	MemoryMi  int `json:"memoryMi"`
	StorageMi int `json:"storageMi"`
}

// RequestedAllocation uses the same defaults as the renderer. Call only on
// a configuration returned by Load under the corresponding policy.
func (c *Config) RequestedAllocation(p Policy, sleeping bool) Allocation {
	var a Allocation
	add := func(r Resources, n int) {
		a.CPUMilli += milli(r.Requests.CPU) * n
		a.MemoryMi += mebi(r.Requests.Memory) * n
	}
	if !sleeping {
		for _, s := range c.Services {
			add(s.Resources, 1)
		}
		for _, w := range c.Workers {
			add(w.Resources, w.Replicas)
		}
	}
	for _, name := range c.EnabledDependencies() {
		add(DependencyResources(name, p), 1)
	}
	if db := c.Dependencies.Postgres; db != nil {
		a.StorageMi = mebi(db.Storage)
	}
	return a
}
