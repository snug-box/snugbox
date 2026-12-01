package plan

import "fmt"

// Assessment freezes a particular catalogue entry, the observations used to
// check it, and the price basis. It contains no provider client.
type Assessment struct {
	Provider   string       `json:"provider"`
	ID         string       `json:"id"`
	Label      string       `json:"label"`
	Region     string       `json:"region_assumption"`
	Catalogue  string       `json:"catalogue_checked"`
	Currency   string       `json:"currency"`
	Monthly    Money        `json:"monthly_cents"`
	Saving     *Money       `json:"estimated_saving_cents,omitempty"`
	Advertised uint64       `json:"advertised_bytes"`
	Usable     uint64       `json:"usable_bytes"`
	Measured   bool         `json:"usable_measured"`
	VCPUs      int          `json:"vcpus"`
	Disk       uint64       `json:"disk_bytes"`
	Transfer   uint64       `json:"transfer_bytes"`
	Required   Requirements `json:"required"`
	Failed     []string     `json:"failed"`
	Unknown    []string     `json:"unknown"`
}

// Assess checks a single bundled plan against the observed requirements.
func (c *Catalogue) Assess(p Plan, snug uint64, b Box, current *Plan, guard bool) Assessment {
	prov, _ := c.Provider(p.ProviderID)
	a := Assessment{Provider: p.ProviderID, ID: p.ID, Label: p.Label, Region: prov.RegionNote, Catalogue: c.Checked, Currency: c.Currency, Monthly: c.Total(p),
		Advertised: p.RAM, Usable: usable(p, b, current), Measured: current != nil && b.MemTotal > 0 && p.ProviderID == current.ProviderID && p.ID == current.ID,
		VCPUs: p.VCPUs, Disk: p.Disk, Transfer: p.Transfer, Required: c.Requirements(p.ProviderID, snug, b), Failed: []string{}, Unknown: []string{}}
	if current != nil {
		saving := c.Total(*current) - a.Monthly
		a.Saving = &saving
	}
	if !p.Available {
		a.Failed = append(a.Failed, "availability")
	}
	if a.Usable < a.Required.RAM {
		a.Failed = append(a.Failed, "ram")
	}
	if float64(a.VCPUs) < a.Required.CPU {
		a.Failed = append(a.Failed, "cpu")
	}
	if a.Disk < a.Required.Disk {
		a.Failed = append(a.Failed, "disk")
	}
	if a.Transfer < a.Required.Transfer {
		a.Failed = append(a.Failed, "transfer")
	}
	if guard {
		a.Failed = append(a.Failed, "host_memory_guard")
	}
	if b.DiskUsed == 0 {
		a.Unknown = append(a.Unknown, "disk usage")
	}
	if b.CPUQ95 == 0 {
		a.Unknown = append(a.Unknown, "CPU demand")
	}
	if b.EgressMonthly == 0 && (!prov.TransferCountsInbound || b.IngressMonthly == 0) {
		a.Unknown = append(a.Unknown, "monthly traffic")
	}
	return a
}

// Lookup matches a provider and plan ID from the bundled catalogue.
func (c *Catalogue) Lookup(key string) (Plan, error) {
	for _, provider := range c.Providers {
		for _, p := range provider.Plans {
			if p.ProviderID+"/"+p.ID == key {
				return p, nil
			}
		}
	}
	return Plan{}, fmt.Errorf("no bundled catalogue plan named %q (use provider/plan)", key)
}
