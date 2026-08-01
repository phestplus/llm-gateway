package cost

import "testing"

func TestEstimate_KnownProvider(t *testing.T) {
	got := Estimate("openai", 1_000_000, 1_000_000)
	want := PricingTable["openai"].InputPerMillionUSD + PricingTable["openai"].OutputPerMillionUSD
	if got != want {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestEstimate_UnknownProviderIsFree(t *testing.T) {
	if got := Estimate("mock-a", 1_000_000, 1_000_000); got != 0 {
		t.Fatalf("expected an unpriced provider to cost 0, got %v", got)
	}
}

func TestTracker_AccumulatesPerTenantPerProvider(t *testing.T) {
	tr := NewTracker()
	tr.Record("tenant-a", "openai", 1000, 500)
	tr.Record("tenant-a", "openai", 2000, 1000)
	tr.Record("tenant-a", "anthropic", 100, 50)
	tr.Record("tenant-b", "openai", 999, 999)

	snapA := tr.Snapshot("tenant-a")
	if snapA["openai"].Requests != 2 {
		t.Fatalf("expected 2 requests recorded for tenant-a/openai, got %d", snapA["openai"].Requests)
	}
	if snapA["openai"].InputTokens != 3000 || snapA["openai"].OutputTokens != 1500 {
		t.Fatalf("expected accumulated tokens 3000/1500, got %d/%d", snapA["openai"].InputTokens, snapA["openai"].OutputTokens)
	}
	if snapA["anthropic"].Requests != 1 {
		t.Fatalf("expected tenant-a's anthropic usage to be tracked separately from openai")
	}

	snapB := tr.Snapshot("tenant-b")
	if snapB["openai"].Requests != 1 {
		t.Fatalf("expected tenant-b's usage to be tracked independently of tenant-a")
	}
}

func TestTracker_UnknownTenantReturnsEmptySnapshot(t *testing.T) {
	tr := NewTracker()
	snap := tr.Snapshot("nobody")
	if len(snap) != 0 {
		t.Fatalf("expected an empty snapshot for an unknown tenant, got %+v", snap)
	}
}
