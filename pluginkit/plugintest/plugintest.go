// SPDX-License-Identifier: Apache-2.0

// Package plugintest checks the promises a plugin makes to its host, from the plugin's own tests.
package plugintest

// Finding is one promise a plugin breaks: the rule it falls under, what is wrong and how to fix it.
type Finding struct {
	Rule    string
	Problem string
	Fix     string
}

const (
	// RuleRegister is the rule that Register answers a plugin, with no error and no panic, whose ID is the manifest id.
	RuleRegister = "register"
	// RuleRegisterTime is the rule that Register returns within the step budget.
	RuleRegisterTime = "register-time"
	// RuleRoutesBeforeStart is the rule that Routes answers a handler and PublicPaths answers, both before Start runs.
	RuleRoutesBeforeStart = "routes-before-start"
	// RuleStopWithoutStart is the rule that Stop returns nil, with no panic, on a plugin that never started.
	RuleStopWithoutStart = "stop-without-start"
	// RuleStartStopAgain is the rule that Start, Stop, Start and Stop each return nil within the step budget.
	RuleStartStopAgain = "start-stop-again"
	// RuleStopTwice is the rule that a second Stop after one Start returns nil within the step budget.
	RuleStopTwice = "stop-twice"
)
