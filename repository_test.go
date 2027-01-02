// SPDX-License-Identifier: BSD-3-Clause

package roost_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/testing/repocheck"
)

func TestRepository(t *testing.T) {
	r := repocheck.Open(t, ".")
	r.SPDX(t, "BSD-3-Clause")
	r.Links(t)
	r.Reached(t)
	r.Plain(t)
}

// make check runs every step of CI, but for these.
func TestWorkflows(t *testing.T) {
	repocheck.Open(t, ".").Workflows(t, repocheck.Workflows{
		Skip: map[string]string{
			"container.yml":   "it only publishes the image of a release",
			"integration.yml": "it needs checkouts of tyto, parliament and updraft",
			"release.yml":     "it only publishes a release",
		},
		Except: map[string]string{
			"make profile":        "it measures, and judges nothing",
			"make test-container": "it needs containers",
			"install net-snmp":    "it sets up the runner",
		},
		RollUp: "verdict",
	})
}

type workflow struct {
	Jobs map[string]struct {
		If    string
		Steps []struct {
			Uses string
			With map[string]string
		}
	}
}

func workflowAt(t *testing.T, file string) (w workflow) {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(text, &w); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return w
}

// No step after a checkout finds the token of its job in the work tree.
func TestCheckoutsLeaveNoToken(t *testing.T) {
	files, _ := filepath.Glob(".github/workflows/*.yml")
	seen := 0
	for _, file := range files {
		for name, job := range workflowAt(t, file).Jobs {
			for _, step := range job.Steps {
				if !strings.HasPrefix(step.Uses, "actions/checkout@") {
					continue
				}
				if seen++; step.With["persist-credentials"] != "false" {
					t.Errorf("%s: a checkout of the job %s lacks persist-credentials: false", file, name)
				}
			}
		}
	}
	if seen == 0 {
		t.Error("no workflow checks anything out")
	}
}

// Branch protection requires the job ci alone, and GitHub counts a required job that was skipped as passed: it has to run, and
// fail, when its workflow is cancelled too.
func TestVerdictOfCancelledRun(t *testing.T) {
	if when := workflowAt(t, ".github/workflows/ci.yml").Jobs["ci"].If; when != "${{ always() }}" {
		t.Errorf("the job ci runs if %q, want always()", when)
	}
}
