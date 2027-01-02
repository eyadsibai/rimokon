// named-tests runs Go tests by name, and fails unless each of them ran. A Mac and the Nix package run some of the
// tests that Linux's own job has, beside the contracts. go test -run passes when a test has another name now, and when
// it skips itself, so those jobs would be green without it (#792).
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// picked are tests of one package.
type picked struct {
	pkg     string
	tests   []string
	maySkip []string // tests, or parts of one, as TestA/part, that have nothing to look at there
}

const config = "./internal/shared/config"

// These took the place of Python's tests of single functions.
var replaced = []picked{
	{pkg: "./internal/cli", tests: []string{"TestRetiredLogCorpusCLI", "TestRetiredLogStoredSecretsCLI", "TestRetiredLogWriteThenReadCLI",
		"TestRetiredLogBundleCLI", "TestStandaloneDebugSwitchAppliesToLogAndQuietCommands", "TestExampleScenesUseRimokonCommands"}},
	{pkg: "./internal/web", tests: []string{"TestPage_ThePagePlaysALinkFromEitherButton", "TestPage_ListsAreRebuiltOnlyWhenTheyChange"}},
	{pkg: "./internal/shared/castv2", tests: []string{"TestGoldenFrameCoverage", "TestGoldenFrames", "TestCodecRandomRoundTrips",
		"TestCodecTruncatedAndFixedWidthFields", "TestBadFrames", "TestUnknownFieldsSkipped"}},
	{pkg: "./internal/sim/heos", tests: []string{"TestRemovedPlayerIsRefusedAndLosesState", "TestAddedPlayerAnswers", "TestStateForAbsentPlayerIsRefused"}},
	{pkg: "./internal/sim/roku", tests: []string{"TestParity_Recorded", "TestECP", "TestSet_WhatTheOtherTook"}},
}

// sets are the tests of each job: those of the Mac's first two jobs (the third builds the Nix package), and those
// that run beside the Nix package, where there's no C compiler.
var sets = map[string][]picked{
	"mac-1": slices.Concat(replaced, []picked{
		{pkg: "./internal/ci", tests: []string{"TestWorkflowEachCheckCanFail", "TestWorkflowWhatCountsAsJoined", "TestDistroCheckFindsGuidesCommands",
			"TestDistroCheckEveryMarkedBlockRuns", "TestDistroCheckUnknownPackageManagerSaysSo", "TestDistroCheckRefusesOutsideContainer",
			"TestNixNativeChecks", "TestAMacRunsTheNamedTests"}},
	}),
	"mac-2": {
		{pkg: "./internal/ci", tests: []string{"TestCIPlanClassification", "TestCIWorkflowSchedulingPolicy", "TestCIWorkflowRequiredGateVerdicts",
			"TestCIWorkflowPlanStepOnMergeCommit", "TestCIExternalWorkflowsWaitForReady", "TestFrozenProtocolFixtureCorpus",
			"TestFrozenOracleCorpusRejectsMissingChangedExtraAndLinkedFiles", "TestFrozenProtocolOracleScheduled",
			"TestSwiftStdinScannerSeesArguments", "TestQMLStdinScannerSeesArrayArguments", "TestPluginKeepsPastedValuesOffArgv",
			"TestMacAppKeepsPastedValuesOffArgv", "TestAURPackagesNeedSamePrograms", "TestAURDefaultInstallKeepsFFmpegAndOptionalExtractor",
			"TestOtherPackagesDoNotWrapOptionalOrTestTools", "TestAURPackagesTakeThePlaceOfTheOldOnes", "TestAURReleaseWorkflowLinesToFillIn",
			"TestAURMessageSaysWhatToDoNext", "TestAURPackagesShareInstallMessage"}},
		{pkg: "./internal/shared/youtube", tests: []string{"TestLinkCases"}},
		// Two folders change places there with a system call of macOS's own
		{pkg: config, tests: []string{"TestMoveFoldersSaysWhenTheOldOneIsBack", "TestMoveFoldersNeverLosesTheOldName",
			"TestMoveFoldersAfterStoppingBeforeTheSwap", "TestMoveFoldersWithoutASwap", "TestMoveFoldersFollowsLinksWithin",
			"TestMoveFoldersOverOneThatFillsUp", "TestMoveFoldersInOnePlace", "TestMoveFoldersBringsWhatsMissing", "TestMoveFoldersRenamesWhatsLearned",
			"TestMoveFoldersLeavesKeysBehindAtADestinationLink", "TestMoveFoldersLeavesSettingsBehindAtALinkedFolder"}},
		// What's said and what the Mac plays come from Rimokon Sound, which macOS's open starts. A stand-in for both runs on
		// Linux too, but there a process's end, a socket's path and a folder for temporary files are others
		{pkg: "./internal/shared/macsound", tests: []string{"TestFind", "TestStart", "TestStart_Trouble", "TestNext"}},
		{pkg: "./internal/shared/microphone", tests: []string{"TestOnAMac", "TestOnAMac_WithoutTheApp", "TestOnAMac_Trouble",
			"TestOnAMac_TMPDIR", "TestOnAMac_ASlowStart", "TestOnAMac_DoneBeforeItRecords", "TestOnAMac_ATap", "TestOnAMac_Stop"}},
	},
	"nix": slices.Concat(replaced, []picked{{pkg: "./internal/shared/youtube", tests: []string{"TestLinkCases"}}}),
}

// event is what go test -json says, as much of it as counts here.
type event struct{ Action, Test, Output string }

// follow shows what the tests say, as go test -v would, and gives how each of them and of their parts ended.
func follow(said io.Reader, show io.Writer) (map[string]string, error) {
	ended := map[string]string{}
	lines := bufio.NewReader(said)
	for {
		line, err := lines.ReadString('\n')
		var e event
		if json.Unmarshal([]byte(line), &e) != nil {
			e.Output = line // go's own words
		}
		if _, failed := fmt.Fprint(show, e.Output); failed != nil {
			return ended, failed
		}
		if e.Test != "" && slices.Contains([]string{"pass", "fail", "skip"}, e.Action) {
			ended[e.Test] = e.Action
		}
		if err == io.EOF {
			return ended, nil
		} else if err != nil {
			return ended, err
		}
	}
}

// run runs the tests and says what is wrong, a line for each.
func (p picked) run(race bool, show io.Writer) (wrong []string) {
	args := []string{"test", "-json", "-count=1", "-run", "^(" + strings.Join(p.tests, "|") + ")$", p.pkg}
	if race {
		args = slices.Insert(args, 1, "-race")
	}
	tests := exec.Command("go", args...)
	tests.Stderr = os.Stderr
	said, err := tests.StdoutPipe()
	if err == nil {
		err = tests.Start()
	}
	if err != nil {
		return []string{fmt.Sprintf("%s: starting go test: %v", p.pkg, err)}
	}
	ended, err := follow(said, show)
	if stopped := tests.Wait(); stopped != nil {
		err = stopped
	}
	if err != nil {
		wrong = append(wrong, fmt.Sprintf("%s: go test: %v", p.pkg, err))
		if len(ended) == 0 {
			return wrong // it says itself why there was nothing to run
		}
	}
	for _, name := range p.tests {
		if ended[name] == "" {
			wrong = append(wrong, fmt.Sprintf("%s: %s didn't run: has it another name now?", p.pkg, name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(ended)) {
		if ended[name] == "skip" && !slices.Contains(p.maySkip, name) {
			wrong = append(wrong, fmt.Sprintf("%s: %s was skipped", p.pkg, name))
		}
	}
	return wrong
}

var errUsage = errors.New("usage: named-tests [-race] mac-1|mac-2|nix")

func run(args []string, show io.Writer) error {
	race := len(args) > 0 && args[0] == "-race"
	if race {
		args = args[1:]
	}
	if len(args) != 1 || sets[args[0]] == nil {
		return errUsage
	}
	var wrong []string
	for _, some := range sets[args[0]] {
		wrong = append(wrong, some.run(race, show)...)
	}
	if len(wrong) > 0 {
		return errors.New(strings.Join(wrong, "\n"))
	}
	return nil
}

func main() {
	err := run(os.Args[1:], os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if err == errUsage {
		os.Exit(2)
	} else if err != nil {
		os.Exit(1)
	}
}
