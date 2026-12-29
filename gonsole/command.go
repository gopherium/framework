// SPDX-License-Identifier: Apache-2.0

package gonsole

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
)

// Command is one command a program or a plugin offers.
type Command struct {
	// Name is the full name, such as status or report:create, in lowercase words joined by hyphens.
	Name string
	// Summary is the one line the listing prints beside the name.
	Summary string
	// Args names the positional arguments in order, each one required.
	Args []string
	// OptionalArgs names the positional arguments after Args in order, which a line may leave out from the last one on.
	OptionalArgs []string
	// Flags declares the command's own flags, nil for none.
	Flags func(fs *flag.FlagSet)
	// Needs names the command's own flags the line must set to a text that is not blank, nil for none.
	Needs []string
	// Writes marks a command that writes to the database.
	Writes bool
	// JSON marks a command that answers one JSON document.
	JSON bool
	// Migrates marks a core command the core schema steps run before.
	Migrates bool
	// Capability names the capability the acting account must hold, empty for none.
	Capability string
	// Run does the command's work.
	Run func(ctx context.Context, call Call) error
}

// Call is what one run of a command receives.
type Call struct {
	// Args holds the positional arguments, one per name in Command.Args, then the given ones of Command.OptionalArgs.
	Args []string
	// Flags maps each of the command's own flags the line set to its value, the engine flags left out.
	Flags map[string]string
	// Stdin is the input a command reads, such as a password.
	Stdin io.Reader
	// Stdout is where a command writes its answer.
	Stdout io.Writer
	// Stderr is where a command writes progress and warnings.
	Stderr io.Writer
	// Env reads the program's settings.
	Env Env
	// JSON reports whether -json was passed.
	JSON bool
	// Apply reports whether the run applies its writes.
	Apply bool
	// Actor is the account the -as flag names.
	Actor string
	// Describe reports a run that needs only command descriptors.
	Describe bool
	// database is the name of the setting that holds the database address.
	database string
	// plugins is the registration of the plugins the run shares.
	plugins *memo
	// handle is the database handle the run shares.
	handle *handle
}

// DatabaseURL returns the program's database address, an error naming an empty setting unless the call describes.
func (c Call) DatabaseURL() (string, error) {
	address, err := c.address()
	if c.Describe {
		return address, nil
	}
	return address, err
}

// address returns the program's database address, an error naming the setting when it is empty.
func (c Call) address() (string, error) {
	if c.database == "" {
		return "", errors.New("gonsole: no database setting in this call")
	}
	return c.Env.Required(c.database)
}

// Plugins returns the registered plugins' command groups and schema steps.
func (c Call) Plugins(ctx context.Context) (Loaded, error) {
	if c.plugins == nil {
		return Loaded{}, errors.New("gonsole: no plugins in this call")
	}
	return c.plugins.answer(ctx, false)
}

// Step is one named schema step.
type Step struct {
	// Name is the step's name in its output line.
	Name string
	// Run applies the step against the database at databaseURL.
	Run func(ctx context.Context, databaseURL string) error
	// RunOn applies the step on the run's one database handle.
	RunOn func(ctx context.Context, db *sql.DB) error
}

// bothForms is the offence of a step that sets both Run and RunOn.
const bothForms = "step %q sets both Run and RunOn"

// neitherForm is the offence of a step that sets neither Run nor RunOn.
const neitherForm = "step %q sets neither Run nor RunOn"

// Apply runs the one form the step sets, Run at address or RunOn on db.
func (s Step) Apply(ctx context.Context, address string, db *sql.DB) error {
	switch {
	case s.Run != nil && s.RunOn != nil:
		return fmt.Errorf("gonsole: "+bothForms, s.Name)
	case s.Run != nil:
		return s.Run(ctx, address)
	case s.RunOn != nil:
		return s.RunOn(ctx, db)
	}
	return fmt.Errorf("gonsole: "+neitherForm, s.Name)
}

// Encode writes v to Stdout as one indented JSON document.
func (c Call) Encode(v any) error {
	encoder := json.NewEncoder(c.Stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(v)
}
