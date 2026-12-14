package runner

import (
	"testing"
	"time"
)

func TestClientSandboxProfileIsBoundIntoCapabilities(t *testing.T) {
	base := t.TempDir()
	signer, err := LoadOrCreateSigner(base+"/control/private.key", base+"/public/runner.pub")
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient("http://127.0.0.1:8791", signer)
	if err != nil {
		t.Fatal(err)
	}
	profile := DefaultSandboxProfile()
	profile.CPUCores = 2
	profile.MemoryGiB = 4
	profile.PIDs = 512
	profile.ArtifactTotalGiB = 3
	profile.ArtifactMaxFiles = 128
	profiled, err := client.WithSandboxProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	capability, err := profiled.signer.IssueCommand(42, 7, CommandRequest{Command: "true"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := LoadVerifier(base + "/public/runner.pub")
	if err != nil {
		t.Fatal(err)
	}
	claim, err := verifier.Verify(capability)
	if err != nil {
		t.Fatal(err)
	}
	if claim.Sandbox == nil || *claim.Sandbox != profile {
		t.Fatalf("signed sandbox profile=%+v, want %+v", claim.Sandbox, profile)
	}
}

func TestSandboxProfileRejectsUnsafeOrInvalidLimits(t *testing.T) {
	base := DefaultSandboxProfile()
	tests := []struct {
		name   string
		change func(*SandboxProfile)
	}{
		{name: "zero cpu", change: func(p *SandboxProfile) { p.CPUCores = 0 }},
		{name: "excessive memory", change: func(p *SandboxProfile) { p.MemoryGiB = 17 }},
		{name: "too few pids", change: func(p *SandboxProfile) { p.PIDs = 127 }},
		{name: "unbounded artifacts", change: func(p *SandboxProfile) { p.ArtifactTotalGiB = 17 }},
		{name: "zero artifact files", change: func(p *SandboxProfile) { p.ArtifactMaxFiles = 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := base
			tt.change(&profile)
			if err := profile.Validate(); err == nil {
				t.Fatal("invalid sandbox profile was accepted")
			}
		})
	}
}
