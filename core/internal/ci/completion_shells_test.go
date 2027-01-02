package ci

import (
	"os"
	"strings"
	"testing"
)

// Install Fish and Zsh in the Linux jobs that run completion tests. Otherwise the tests skip those
// shells.
func TestLinuxCompletionContractsProvisionShells(t *testing.T) {
	workflow, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	const install = "        run: .github/apt-install.sh fish zsh"
	for _, tc := range []struct{ job, execution string }{
		{"contract-go", casterContractRun + "normal"},
		{"go", goTestRun},
		{"contract-one-loopback", casterContractRun + "loopback"},
	} {
		t.Run(tc.job, func(t *testing.T) {
			job := nativeJob(t, string(workflow), tc.job)
			before, run := beforeAndStep(t, job, tc.execution)
			if !strings.Contains(run, "RIMOKON_CONTRACT_STRICT") {
				t.Fatal("missing strict Go contract execution")
			}
			step := proofStep(t, before, strings.TrimSpace(install)) // before the strict contracts
			if !strings.Contains("\n"+step+"\n", "\n"+install+"\n") {
				t.Fatal("the completion contract provisioning must install both shells")
			}
			for _, line := range strings.Split(step, "\n") {
				value, continueOnError := strings.CutPrefix(line, "        continue-on-error:")
				if strings.HasPrefix(line, "        if:") || continueOnError && strings.TrimSpace(value) != "false" {
					t.Error("shell provisioning must run and fail the job if it fails")
				}
			}
		})
	}

}
