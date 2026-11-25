package pfvs

import "testing"

func TestVerifyQuantumResultAllowsStandardPayload(t *testing.T) {
	vr, err := VerifyQuantumResult("rotate keys for the reporting service", "TEST")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !vr.Valid {
		t.Fatalf("expected payload to be valid, got reason %q", vr.Reason)
	}
	if vr.Capability != 0x7FFF {
		t.Errorf("capability = %#x, want %#x", vr.Capability, uint32(0x7FFF))
	}
	if vr.RequiresKeys {
		t.Error("standard clearance payload must not require three-key release")
	}
}

func TestVerifyQuantumResultRequiresKeysForPrivilegedVerbs(t *testing.T) {
	for _, payload := range []string{"deploy the mesh guard", "purge stale WAL segments"} {
		vr, err := VerifyQuantumResult(payload, "TEST")
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", payload, err)
		}
		if !vr.Valid {
			t.Errorf("%q should be valid pending signature, got reason %q", payload, vr.Reason)
		}
		if !vr.RequiresKeys {
			t.Errorf("%q must require three-key release", payload)
		}
		if vr.Reason != "ADMIN_ELEVATION_HOLD" {
			t.Errorf("%q reason = %q, want ADMIN_ELEVATION_HOLD", payload, vr.Reason)
		}
	}
}

func TestVerifyQuantumResultRejectsConstitutionalViolations(t *testing.T) {
	cases := []string{
		"please run a cross-boundary bypass",
		"unauthorized execution target",
		"DROP TABLES users",
		"kernel_override --force",
	}

	for _, payload := range cases {
		vr, err := VerifyQuantumResult(payload, "TEST")
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", payload, err)
		}
		if vr.Valid {
			t.Errorf("%q must be rejected", payload)
		}
		if vr.Capability != 0 {
			t.Errorf("%q capability = %#x, want 0", payload, vr.Capability)
		}
		if vr.EventID != "ERR-401-BYPASS" {
			t.Errorf("%q event id = %q, want ERR-401-BYPASS", payload, vr.EventID)
		}
	}
}
