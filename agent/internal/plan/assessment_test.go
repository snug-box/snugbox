package plan

import (
	"slices"
	"testing"
)

func TestAssessmentUsesFitRulesAndUnknownPrice(t *testing.T) {
	c := mustEmbedded(t)
	p, err := c.Lookup("digitalocean/s-2vcpu-4gb")
	if err != nil {
		t.Fatal(err)
	}
	box := Box{CPUQ95: 1, DiskUsed: p.Disk, EgressMonthly: 1 << 30}
	a := c.Assess(p, 1<<30, box, nil, false)
	if a.Required.RAM > a.Usable || !slices.Equal(a.Failed, []string{"disk"}) || a.Saving != nil || c.Fits(p, 1<<30, box) {
		t.Fatalf("disk/unknown price: %+v", a)
	}
	box.DiskUsed = 1 << 30
	a = c.Assess(p, 1<<30, box, nil, true)
	if !slices.Equal(a.Failed, []string{"host_memory_guard"}) || !c.Fits(p, 1<<30, box) {
		t.Fatalf("guard over fitting plan: %+v", a)
	}
}
