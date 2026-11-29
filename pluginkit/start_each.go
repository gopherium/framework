// SPDX-License-Identifier: Apache-2.0

package pluginkit

import (
	"context"
	"time"
)

// Step names the part of a plugin's boot a [Failure] happened in.
type Step string

const (
	// StepMigrate is the migration pass, and a plugin that fails it does not start.
	StepMigrate Step = "migrate"
	// StepRecord is the note of a migration that ran, and a plugin that fails it still starts.
	StepRecord Step = "record"
	// StepStart is a plugin's Start.
	StepStart Step = "start"
	// StepRegister is a plugin's Register, called by [RegisterEach].
	StepRegister Step = "register"
	// StepRoutes is a plugin's Routes and PublicPaths, read by [RoutesEach].
	StepRoutes Step = "routes"
	// StepRoles is the application's declaration of a plugin's roles, named here so every application uses one word.
	StepRoles Step = "roles"
)

// Failure is one step one plugin failed, or was still waiting for when the context ended.
type Failure struct {
	ID   string
	Step Step
	// Panicked is true only for a panic this step recovered, never for an error that merely holds one.
	Panicked bool
	// Err is the whole error, the plugin id and the step in front, as a log line prints it.
	Err error
	// Reason is the plugin's own error with nothing in front, which a pause records beside the step.
	Reason string
}

// StartedPlugin is one plugin whose Start returned nil, and how long that Start took.
type StartedPlugin struct {
	ID   string
	Took time.Duration
}

// StartOutcome is what [Host.StartEach] answers, both lists in registration order, a failed record beside its start.
type StartOutcome struct {
	Started []StartedPlugin
	Failed  []Failure
}

// StartEach migrates then starts each plugin on its own past any failure, stopping none, and errs only on a store read.
func (h *Host) StartEach(ctx context.Context) (StartOutcome, error) {
	versions, err := h.readVersions(ctx)
	if err != nil {
		return StartOutcome{}, err
	}
	migrations := make([]Failure, len(h.plugins))
	for i, p := range h.plugins {
		migrations[i] = h.migrateUnlessEnded(ctx, p, versions)
	}
	var outcome StartOutcome
	for i, p := range h.plugins {
		outcome.startAfter(ctx, p, migrations[i])
	}
	return outcome, nil
}

// migrateUnlessEnded migrates plugin while ctx lasts, answering a [Failure] whose Err is nil when nothing failed.
func (h *Host) migrateUnlessEnded(ctx context.Context, plugin Plugin, versions map[string]string) Failure {
	if err := runPluginOperation(ctx, plugin.ID(), string(StepMigrate), context.Context.Err); err != nil {
		return failureOf(plugin.ID(), StepMigrate, err)
	}
	step, err := h.migrateUnlessCurrent(ctx, plugin, versions)
	return failureOf(plugin.ID(), step, err)
}

// startAfter lists what plugin's migration did when it failed, then starts plugin unless that failure rules it out.
func (o *StartOutcome) startAfter(ctx context.Context, plugin Plugin, migration Failure) {
	if migration.Err != nil {
		o.Failed = append(o.Failed, migration)
	}
	if migration.Err != nil && migration.Step != StepRecord {
		return
	}
	startTime := time.Now()
	err := runPluginOperation(ctx, plugin.ID(), string(StepStart), context.Context.Err)
	if err == nil {
		err = runPluginOperation(ctx, plugin.ID(), string(StepStart), plugin.Start)
	}
	if err != nil {
		o.Failed = append(o.Failed, failureOf(plugin.ID(), StepStart, err))
		return
	}
	o.Started = append(o.Started, StartedPlugin{ID: plugin.ID(), Took: time.Since(startTime)})
}

// failureOf returns the failure of the plugin id at step, its reason read by [runWithRecover], calling no plugin code.
func failureOf(id string, step Step, err error) Failure {
	failure := Failure{ID: id, Step: step, Err: err}
	switch runError := err.(type) {
	case callPanic:
		failure.Panicked, failure.Reason = true, "panicked: "+runError.value
	case *callError:
		failure.Reason = runError.text
	}
	return failure
}
