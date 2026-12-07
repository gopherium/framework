// SPDX-License-Identifier: Apache-2.0

package gonsole

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
)

// engineCommands returns the commands the engine owns in the program.
func (r *runner) engineCommands() []Command {
	list := func(ctx context.Context, call Call) error {
		return r.list(ctx, call.Stdout)
	}
	commands := []Command{
		{Name: "help", Summary: "print the help of one command", Run: list},
		{Name: "list", Summary: "list every command", Run: list},
		{Name: "version", Summary: "print the version", JSON: true, Run: r.version},
		{Name: "check", Summary: "check every setting, every plugin and every command name", Run: r.check},
	}
	if r.program.Serve != nil {
		commands = append(commands, Command{Name: "serve", Summary: "run the server", Run: r.serve})
	}
	if len(r.program.Migrations) > 0 || r.program.Plugins != nil {
		migrate := func(ctx context.Context, call Call) error {
			_, err := r.migrateAll(ctx, call, call.Stdout)
			return err
		}
		commands = append(commands, Command{Name: "migrate", Summary: "apply every schema step", Run: migrate})
	}
	if r.program.Seed != nil || r.program.Plugins != nil {
		commands = append(commands, Command{
			Name: "seed", Summary: "store the demo data", Flags: r.seedFlags(), Writes: true, Run: r.seed,
		})
	}
	return commands
}

// allowMailRelayFlag is the name of the seed flag that stores the demo data while the mail relay setting is set.
const allowMailRelayFlag = "allow-mail-relay"

// seedFlags returns the declaration of the seed's own flags, nil for a program that names no mail relay setting.
func (r *runner) seedFlags() func(fs *flag.FlagSet) {
	if r.program.MailRelaySetting == "" {
		return nil
	}
	return func(fs *flag.FlagSet) {
		fs.Bool(allowMailRelayFlag, false, "store the demo data although a mail relay is set")
	}
}

// check reads the runtime limits, runs the program's settings check, registers the plugins and answers they are valid.
func (r *runner) check(ctx context.Context, call Call) error {
	_, err := call.Env.RuntimeLimits()
	if r.program.Validate != nil {
		err = errors.Join(err, r.program.Validate(ctx, call))
	}
	if err != nil {
		return err
	}
	if err := r.plugged(ctx, call); err != nil {
		return err
	}
	_, err = io.WriteString(call.Stdout, "settings, plugins and command names are valid\n")
	return err
}

// serve refuses runtime limits it cannot read, then runs the program's server.
func (r *runner) serve(ctx context.Context, call Call) error {
	if _, err := call.Env.RuntimeLimits(); err != nil {
		return err
	}
	return r.program.Serve(ctx, call)
}

// plugged registers the plugins and returns what failed to load, the plugin failures before the offences.
func (r *runner) plugged(ctx context.Context, call Call) error {
	loaded, err := call.Plugins(ctx)
	if err != nil {
		return err
	}
	return errors.Join(append([]error{loaded.Failed}, r.plugins.audit.offences...)...)
}

// version prints the program's name and version, as one document with -json.
func (r *runner) version(_ context.Context, call Call) error {
	version := cmp.Or(r.program.Version, "(devel)")
	if call.JSON {
		return call.Encode(struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}{r.program.Name, version})
	}
	_, err := fmt.Fprintf(call.Stdout, "%s %s\n", r.program.Name, version)
	return err
}

// seed stores the demo data over a migrated schema, a dry run until -yes.
func (r *runner) seed(ctx context.Context, call Call) error {
	if err := r.checkMailRelayAllowed(call); err != nil {
		return err
	}
	if !call.Apply {
		_, err := io.WriteString(call.Stdout, "would store the demo data\n")
		return err
	}
	plugins, err := r.migrateAll(ctx, call, call.Stderr)
	if err != nil {
		return err
	}
	return r.storeDemoData(ctx, call, plugins)
}

// checkMailRelayAllowed returns the error of a seed while the mail relay setting is set and the line does not allow it.
func (r *runner) checkMailRelayAllowed(call Call) error {
	if !r.isMailRelaySet(call) || call.Flags[allowMailRelayFlag] == "true" {
		return nil
	}
	return fmt.Errorf("seed: %s is set, pass -%s to store the demo data anyway",
		call.Env.Key(r.program.MailRelaySetting), allowMailRelayFlag)
}

// isMailRelaySet reports whether the program names a mail relay setting and that setting holds a value.
func (r *runner) isMailRelaySet(call Call) bool {
	setting := r.program.MailRelaySetting
	return setting != "" && call.Env.Value(setting) != ""
}

// storeDemoData stores the core demo data and then every plugin's, and warns that demo data is for development only.
func (r *runner) storeDemoData(ctx context.Context, call Call, plugins Loaded) error {
	if r.program.Seed != nil {
		if err := r.program.Seed(ctx, call); err != nil {
			return err
		}
	}
	if err := optional(ctx, plugins.Seed); err != nil {
		return err
	}
	r.warn("demo data is for development only, never seed a production database")
	return nil
}

// migrate applies the core schema steps under the lock, writing one line per applied step to w.
func (r *runner) migrate(ctx context.Context, call Call, w io.Writer) error {
	return r.locked(ctx, call, func(address string) error {
		return r.steps(ctx, call, address, w)
	})
}

// migrateAll applies the core schema steps and then every plugin's schema under the lock and returns the plugins.
func (r *runner) migrateAll(ctx context.Context, call Call, w io.Writer) (Loaded, error) {
	var loaded Loaded
	err := r.locked(ctx, call, func(address string) (err error) {
		if err = r.steps(ctx, call, address, w); err != nil {
			return err
		}
		loaded, err = r.migratePlugins(ctx, call, w)
		return err
	})
	return loaded, err
}

// locked runs apply over the program's database address while it holds the schema lock.
func (r *runner) locked(ctx context.Context, call Call, apply func(address string) error) (err error) {
	address, err := call.DatabaseURL()
	if err != nil {
		return err
	}
	release, err := r.lock(ctx, address)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release(context.WithoutCancel(ctx))) }()
	return apply(address)
}

// steps applies the core schema steps at address or on the run's handle, writing one line per applied step to w.
func (r *runner) steps(ctx context.Context, call Call, address string, w io.Writer) error {
	db, err := r.stepHandle(ctx, call)
	if err != nil {
		return err
	}
	for _, step := range r.program.Migrations {
		if err := step.Apply(ctx, address, db); err != nil {
			return fmt.Errorf("migrate %s: %w", step.Name, err)
		}
		if _, err := fmt.Fprintf(w, "migrated %s\n", step.Name); err != nil {
			return err
		}
	}
	return nil
}

// stepHandle returns the run's database handle when a core schema step runs on it, nil when none does.
func (r *runner) stepHandle(ctx context.Context, call Call) (*sql.DB, error) {
	if !slices.ContainsFunc(r.program.Migrations, func(step Step) bool { return step.RunOn != nil }) {
		return nil, nil
	}
	return call.DB(ctx)
}

// migratePlugins applies every plugin's schema and writes its line to w, nothing in a program without plugins.
func (r *runner) migratePlugins(ctx context.Context, call Call, w io.Writer) (Loaded, error) {
	if r.program.Plugins == nil {
		return Loaded{}, nil
	}
	loaded, err := call.Plugins(ctx)
	if err != nil {
		return loaded, err
	}
	if loaded.Failed != nil {
		return loaded, loaded.Failed
	}
	if err := optional(ctx, loaded.Migrate); err != nil {
		return loaded, fmt.Errorf("migrate plugins: %w", err)
	}
	_, err = io.WriteString(w, "migrated plugins\n")
	return loaded, err
}

// lock takes the program's schema lock on the database at address and returns its release, a no-op without Lock.
func (r *runner) lock(ctx context.Context, address string) (func(context.Context) error, error) {
	if r.program.Lock == nil {
		return func(context.Context) error { return nil }, nil
	}
	release, err := r.program.Lock(ctx, address)
	if err != nil {
		return nil, fmt.Errorf("lock the schema: %w", err)
	}
	return func(ctx context.Context) error {
		if err := release(ctx); err != nil {
			return fmt.Errorf("release the schema lock: %w", err)
		}
		return nil
	}, nil
}
