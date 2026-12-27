package catalog

import (
	"context"
	"testing"
)

func TestKYCFormats(t *testing.T) {
	// A real-shaped GSTIN (Karnataka sample from the GST portal's docs).
	for _, g := range []string{"29AAGCB7383J1Z4", "27AAPFU0939F1ZV"} {
		if !ValidGSTIN(g) {
			t.Errorf("%s should pass", g)
		}
	}
	for _, g := range []string{"29AAGCB7383J1Z5", "29AAGCB7383J1X4", "29aagcb7383j1z4", "29AAGCB7383J1Z"} {
		if ValidGSTIN(g) {
			t.Errorf("%s should fail", g)
		}
	}
	if !GSTINHasPAN("29AAGCB7383J1Z4", "AAGCB7383J") || GSTINHasPAN("29AAGCB7383J1Z4", "ABCPD1234E") {
		t.Error("PAN inside GSTIN")
	}
	if !ValidPAN("ABCPD1234E") || ValidPAN("ABCXD1234E") || ValidPAN("ABCPD12345") {
		t.Error("PAN")
	}
	if !ValidFSSAI("12819019000123") || ValidFSSAI("32819019000123") || ValidFSSAI("1281901900012") {
		t.Error("FSSAI")
	}
	if !ValidIFSC("SBIN0001234") || ValidIFSC("SBIN1001234") || !ValidAccount("000123456789") || ValidAccount("12345678") {
		t.Error("bank")
	}
	if compact(" abcpd-1234 e ") != "ABCPD1234E" {
		t.Error("compact")
	}
	for in, want := range map[string]string{"98300 12345": "+919830012345", "+91 9830012345": "+919830012345", "09830012345": "+919830012345", "5830012345": ""} {
		got, _ := NormalizeMobile(in)
		if got != want {
			t.Errorf("mobile %q = %q", in, got)
		}
	}
}

func TestSimulatedVerifier(t *testing.T) {
	v := SimulatedVerifier{}
	ctx := context.Background()
	if c := v.FSSAI(ctx, "12819019000123", "Mitas"); c.Status != "verified" || !c.Simulated {
		t.Errorf("fssai: %+v", c)
	}
	if c := v.Bank(ctx, "123456780000", "SBIN0001234", "Mita Das"); c.Status != "failed" {
		t.Errorf("bank 0000 should fail: %+v", c)
	}
	if c := v.PAN(ctx, "ABCPD0000E", "Mita Das"); c.Status != "failed" {
		t.Errorf("pan 0000 should fail: %+v", c)
	}
}
