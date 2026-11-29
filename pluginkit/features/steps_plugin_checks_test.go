// SPDX-License-Identifier: Apache-2.0

package features_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/gopherium/framework/pluginkit"
	"github.com/gopherium/framework/pluginkit/plugintest"
	"github.com/gopherium/framework/pluginkit/wire"
)

// errorCallsPattern matches the words a step names each call of the fake plugin by that can answer an error.
const errorCallsPattern = `Register|Stop before any Start|the first Start|the Stop after the first Start|` +
	`the second Start|the Stop after the second Start|the second Stop after the first Start`

// callsPattern matches the words a step names each call of the fake plugin by.
const callsPattern = `Routes|PublicPaths|` + errorCallsPattern

// startCallNames names each Start of a fake plugin by the count of Starts before it.
var startCallNames = []string{"the first Start", "the second Start"}

// stopCallNames names each Stop of a fake plugin by the count of Starts before it, then the count of Stops since.
var stopCallNames = [][]string{
	{"Stop before any Start"},
	{"the Stop after the first Start", "the second Stop after the first Start"},
	{"the Stop after the second Start"},
}

// firstCallOfEachCheck names the first call each check makes of the plugin it registers, none for the register check.
var firstCallOfEachCheck = []string{
	"", "Routes", "PublicPaths", "Stop before any Start", "the first Start", "the first Start",
}

// fakeDeps is what a plugin checks scenario lends each Register: the count of dependencies built, this one included.
type fakeDeps struct{ buildNumber int }

// startStopCall is one Start or Stop a fake plugin ran: the method, when it ran and when the context it got ends.
type startStopCall struct {
	method      string
	calledAt    time.Time
	deadline    time.Time
	hasDeadline bool
}

// pluginChecksWorld is what one scenario of the plugin checks feature fakes, records and finds.
type pluginChecksWorld struct {
	mu                 sync.Mutex
	endOfScenario      chan struct{}
	pluginID           string
	claimedID          string
	hasRoutes          bool
	hasRoutesLock      bool
	keepsPortAfterStop bool
	isPortInUse        bool
	answersNoPlugin    bool
	answersNoHandler   bool
	faults             map[string]func()
	callErrors         map[string]error
	builtDeps          []fakeDeps
	receivedDeps       []fakeDeps
	plugins            []*fakePlugin
	startStopCalls     []startStopCall
	findings           []plugintest.Finding
	manifest           wire.Manifest
	reservedIDs        []string
	idCheckErr         error
}

// fakePlugin is the plugin each Register of a plugin checks scenario builds, whose calls run the scenario's faults.
type fakePlugin struct {
	world               *pluginChecksWorld
	id                  string
	startCount          int
	stopCountSinceStart int
	firstCall           string
	// routesLock is the lock Routes and PublicPaths take, and nil when the scenario gives the plugin none.
	routesLock chan struct{}
}

// ID returns the id the plugin calls itself.
func (p *fakePlugin) ID() string {
	return p.id
}

// Start notes the call and its context, takes the port the scenario gives, then answers the error of this Start.
func (p *fakePlugin) Start(ctx context.Context) error {
	call := p.startCallName()
	p.noteFirstCall(call)
	p.world.recordCall(ctx, "Start")
	if err := p.world.takePort(); err != nil {
		return err
	}
	return p.world.answerCall(call)
}

// Stop notes the call and its context, then runs the fault of this Stop and answers its error.
func (p *fakePlugin) Stop(ctx context.Context) error {
	call := p.stopCallName()
	p.noteFirstCall(call)
	p.world.recordCall(ctx, "Stop")
	return p.world.answerCall(call)
}

// noteFirstCall notes the call these words name as the plugin's first call, unless it got one before.
func (p *fakePlugin) noteFirstCall(call string) {
	p.world.mu.Lock()
	defer p.world.mu.Unlock()
	p.firstCall = cmp.Or(p.firstCall, call)
}

// startCallName counts one more Start of the plugin, with no Stop since, and returns the words naming it.
func (p *fakePlugin) startCallName() string {
	p.world.mu.Lock()
	defer p.world.mu.Unlock()
	name := startCallNames[p.startCount]
	p.startCount++
	p.stopCountSinceStart = 0
	return name
}

// stopCallName counts one more Stop of the plugin and returns the words naming it after the Starts and Stops it ran.
func (p *fakePlugin) stopCallName() string {
	p.world.mu.Lock()
	defer p.world.mu.Unlock()
	name := stopCallNames[p.startCount][p.stopCountSinceStart]
	p.stopCountSinceStart++
	return name
}

// fakePluginWithRoutes is a fake plugin with routes and public paths.
type fakePluginWithRoutes struct{ *fakePlugin }

// Routes runs the scenario's fault for Routes under the routes lock, then answers a handler, or none when told to.
func (p fakePluginWithRoutes) Routes() http.Handler {
	releaseLock := p.takeRoutesLock()
	defer releaseLock()
	p.noteFirstCall("Routes")
	p.world.runFault("Routes")
	return p.world.routesHandler()
}

// PublicPaths runs the scenario's fault for PublicPaths under the routes lock, then answers one public path.
func (p fakePluginWithRoutes) PublicPaths() []string {
	releaseLock := p.takeRoutesLock()
	defer releaseLock()
	p.noteFirstCall("PublicPaths")
	p.world.runFault("PublicPaths")
	return []string{"/health"}
}

// takeRoutesLock waits for the routes lock and takes it, when the plugin has one, and returns the release of it.
func (p *fakePlugin) takeRoutesLock() (releaseLock func()) {
	if p.routesLock == nil {
		return func() {}
	}
	p.routesLock <- struct{}{}
	return func() { <-p.routesLock }
}

// recordCall notes that the Start or Stop method ran now with ctx, and when ctx ends.
func (w *pluginChecksWorld) recordCall(ctx context.Context, method string) {
	deadline, hasDeadline := ctx.Deadline()
	call := startStopCall{method: method, calledAt: time.Now(), deadline: deadline, hasDeadline: hasDeadline}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.startStopCalls = append(w.startStopCalls, call)
}

// takePort marks the port in use when the plugin keeps it after Stop, answering an error when it is in use already.
func (w *pluginChecksWorld) takePort() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.keepsPortAfterStop {
		return nil
	}
	if w.isPortInUse {
		return errors.New("port in use")
	}
	w.isPortInUse = true
	return nil
}

// runFault runs the fault the scenario gives the call these words name, if it gives one.
func (w *pluginChecksWorld) runFault(call string) {
	w.mu.Lock()
	fault := w.faults[call]
	w.mu.Unlock()
	if fault != nil {
		fault()
	}
}

// answerCall runs the fault the scenario gives the call these words name and returns the error it answers, or nil.
func (w *pluginChecksWorld) answerCall(call string) error {
	w.runFault(call)
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.callErrors[call]
}

// routesHandler returns the handler the fake plugin's Routes answers, or nil when the scenario says it answers none.
func (w *pluginChecksWorld) routesHandler() http.Handler {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.answersNoHandler {
		return nil
	}
	return http.NotFoundHandler()
}

// register notes the deps it received, runs the scenario's fault for Register and answers a new fake plugin.
func (w *pluginChecksWorld) register(deps fakeDeps) (pluginkit.Plugin, error) {
	w.mu.Lock()
	w.receivedDeps = append(w.receivedDeps, deps)
	w.mu.Unlock()
	if err := w.answerCall("Register"); err != nil {
		return nil, err
	}
	return w.newPlugin(), nil
}

// newPlugin returns and notes a new fake plugin as the scenario describes it, or nil when Register answers no plugin.
func (w *pluginChecksWorld) newPlugin() pluginkit.Plugin {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.answersNoPlugin {
		return nil
	}
	plugin := &fakePlugin{world: w, id: cmp.Or(w.claimedID, w.pluginID)}
	if w.hasRoutesLock {
		plugin.routesLock = make(chan struct{}, 1)
	}
	w.plugins = append(w.plugins, plugin)
	if !w.hasRoutes {
		return plugin
	}
	return fakePluginWithRoutes{plugin}
}

// newDeps builds the dependencies of one more Register, noting each.
func (w *pluginChecksWorld) newDeps() fakeDeps {
	w.mu.Lock()
	defer w.mu.Unlock()
	deps := fakeDeps{buildNumber: len(w.builtDeps) + 1}
	w.builtDeps = append(w.builtDeps, deps)
	return deps
}

// keepEveryPromise names the fake plugin id, which keeps every promise no other step breaks.
func (w *pluginChecksWorld) keepEveryPromise(id string) {
	w.pluginID = id
}

// leaveOutRoutes names the fake plugin id and gives it no routes and no public paths.
func (w *pluginChecksWorld) leaveOutRoutes(id string) {
	w.pluginID = id
	w.hasRoutes = false
}

// addRoutesLock names the fake plugin id and has its Routes and PublicPaths each take one lock the plugin holds.
func (w *pluginChecksWorld) addRoutesLock(id string) {
	w.pluginID = id
	w.hasRoutesLock = true
}

// keepPortAfterStop names the fake plugin id and has each Start take one port that no Stop releases.
func (w *pluginChecksWorld) keepPortAfterStop(id string) {
	w.pluginID = id
	w.keepsPortAfterStop = true
}

// answerError names the fake plugin id and has the call these words name answer an error with text.
func (w *pluginChecksWorld) answerError(id, text, call string) {
	w.pluginID = id
	w.callErrors[call] = errors.New(text)
}

// addFault names the fake plugin id and gives the call these words name the fault.
func (w *pluginChecksWorld) addFault(id, call string, fault func()) {
	w.pluginID = id
	w.faults[call] = fault
}

// panicIn names the fake plugin id and has the call these words name panic with value.
func (w *pluginChecksWorld) panicIn(id, value, call string) {
	w.addFault(id, call, func() { panic(value) })
}

// blockCall names the fake plugin id and has the call these words name return only when the scenario ends.
func (w *pluginChecksWorld) blockCall(id, call string) {
	w.addFault(id, call, func() { <-w.endOfScenario })
}

// delayRegister names the fake plugin id and has its Register take the duration text, or less when the scenario ends.
func (w *pluginChecksWorld) delayRegister(id, text string) error {
	delay, err := time.ParseDuration(text)
	if err != nil {
		return err
	}
	w.addFault(id, "Register", func() {
		select {
		case <-time.After(delay):
		case <-w.endOfScenario:
		}
	})
	return nil
}

// answerNoPlugin names the fake plugin id and has its Register answer no plugin and no error.
func (w *pluginChecksWorld) answerNoPlugin(id string) {
	w.pluginID = id
	w.answersNoPlugin = true
}

// answerNoHandler names the fake plugin id and has its Routes answer no handler.
func (w *pluginChecksWorld) answerNoHandler(id string) {
	w.pluginID = id
	w.answersNoHandler = true
}

// claimID names the fake plugin id and has its ID answer name in place of id.
func (w *pluginChecksWorld) claimID(id, name string) {
	w.pluginID = id
	w.claimedID = name
}

// checkLifecycle checks the lifecycle of the plugin id with the time limit text, noting the findings.
func (w *pluginChecksWorld) checkLifecycle(id, text string) error {
	stepBudget, err := time.ParseDuration(text)
	if err != nil {
		return err
	}
	registration := pluginkit.Registration[fakeDeps, pluginkit.Plugin]{ID: id, Register: w.register}
	w.findings = plugintest.LifecycleFindings(registration, w.newDeps, stepBudget)
	return nil
}

// noFinding checks that the check gave no finding.
func (w *pluginChecksWorld) noFinding() error {
	if len(w.findings) > 0 {
		return fmt.Errorf("the check gives %+v, want no finding", w.findings)
	}
	return nil
}

// oneFindingUnder checks that the check gave one finding, under rule.
func (w *pluginChecksWorld) oneFindingUnder(rule string) error {
	if len(w.findings) != 1 || w.findings[0].Rule != rule {
		return fmt.Errorf("the check gives %+v, want one finding under %q", w.findings, rule)
	}
	return nil
}

// findingReads checks that the part, problem or fix, of the check's one finding reads want.
func (w *pluginChecksWorld) findingReads(part, want string) error {
	if len(w.findings) != 1 {
		return fmt.Errorf("the check gives %+v, want one finding", w.findings)
	}
	got := map[string]string{"problem": w.findings[0].Problem, "fix": w.findings[0].Fix}[part]
	if got != want {
		return fmt.Errorf("its %s reads %q, want %q", part, got, want)
	}
	return nil
}

// findingsInOrder checks that the check gave one finding for each row of table, with its rule and problem, in order.
func (w *pluginChecksWorld) findingsInOrder(table *godog.Table) error {
	columns := columnsOf(table)
	var got, want [][2]string
	for _, finding := range w.findings {
		got = append(got, [2]string{finding.Rule, finding.Problem})
	}
	for _, row := range table.Rows[1:] {
		want = append(want, [2]string{row.Cells[columns["rule"]].Value, row.Cells[columns["problem"]].Value})
	}
	if !slices.Equal(got, want) {
		return fmt.Errorf("the check gives the rules and problems %q, want %q", got, want)
	}
	return nil
}

// onePluginPerCheck checks that each check of id ran on its own plugin, from dependencies built for it alone.
func (w *pluginChecksWorld) onePluginPerCheck(id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.builtDeps) != len(w.receivedDeps) {
		return fmt.Errorf("dependencies were built %d times for %d Registers of %s",
			len(w.builtDeps), len(w.receivedDeps), id)
	}
	if !slices.Equal(w.receivedDeps, w.builtDeps) {
		return fmt.Errorf("the Registers of %s received %+v, want %+v", id, w.receivedDeps, w.builtDeps)
	}
	firstCalls := make([]string, 0, len(w.plugins))
	for _, plugin := range w.plugins {
		firstCalls = append(firstCalls, plugin.firstCall)
	}
	if !slices.Equal(firstCalls, firstCallOfEachCheck) {
		return fmt.Errorf("the plugins of %s got the first calls %q, want a plugin of its own for each check, getting %q",
			id, firstCalls, firstCallOfEachCheck)
	}
	return nil
}

// contextsEndWithin checks that each Start and Stop of the plugin id got a context that ends within text of the call.
func (w *pluginChecksWorld) contextsEndWithin(id, text string) error {
	limit, err := time.ParseDuration(text)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	methodsThatRan := map[string]bool{}
	for _, call := range w.startStopCalls {
		if !call.hasDeadline {
			return fmt.Errorf("a %s of %s got a context with no deadline", call.method, id)
		}
		if latestDeadline := call.calledAt.Add(limit); call.deadline.After(latestDeadline) {
			return fmt.Errorf("a %s of %s got a context that ends at %v, want by %v",
				call.method, id, call.deadline, latestDeadline)
		}
		methodsThatRan[call.method] = true
	}
	if !methodsThatRan["Start"] || !methodsThatRan["Stop"] {
		return fmt.Errorf("the check ran %+v on %s, want at least one Start and one Stop", w.startStopCalls, id)
	}
	return nil
}

// buildManifest gives the manifest the id and the parts, a backend or only a frontend.
func (w *pluginChecksWorld) buildManifest(id, parts string) {
	if parts == "a backend" {
		w.manifest = wire.Manifest{ID: id, Name: id, Backend: "example.com/app/plugins/" + id}
		return
	}
	w.manifest = wire.Manifest{ID: id, Name: id, Frontend: "@example/plugin-" + id}
}

// reserveIDs has the application reserve the ids of list.
func (w *pluginChecksWorld) reserveIDs(list string) {
	w.reservedIDs = names(list)
}

// checkID checks the manifest's id against the reserved ids, noting the error.
func (w *pluginChecksWorld) checkID() {
	w.idCheckErr = wire.CheckID(w.manifest, w.reservedIDs)
}

// idCheckPasses checks that the id check answered no error.
func (w *pluginChecksWorld) idCheckPasses() error {
	if w.idCheckErr != nil {
		return fmt.Errorf("the id check rejects the id with: %v", w.idCheckErr)
	}
	return nil
}

// idCheckRejectsWith checks that the id check answered an error reading want.
func (w *pluginChecksWorld) idCheckRejectsWith(want string) error {
	if w.idCheckErr == nil || w.idCheckErr.Error() != want {
		return fmt.Errorf("the id check answers %v, want the error %q", w.idCheckErr, want)
	}
	return nil
}

// endScenario closes the channel each held call of the scenario waits on, returning every one of those calls.
func (w *pluginChecksWorld) endScenario(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
	close(w.endOfScenario)
	return ctx, nil
}

// givenPluginChecks registers the steps that name the fake plugin and the promises it breaks.
func givenPluginChecks(sc *godog.ScenarioContext, w *pluginChecksWorld) {
	sc.Step(`^the plugin "([^"]*)" keeps every promise$`, w.keepEveryPromise)
	sc.Step(`^the plugin "([^"]*)" has no routes and no public paths$`, w.leaveOutRoutes)
	sc.Step(`^the plugin "([^"]*)" guards Routes and PublicPaths with one lock$`, w.addRoutesLock)
	sc.Step(`^the plugin "([^"]*)" keeps its port after Stop$`, w.keepPortAfterStop)
	sc.Step(`^the plugin "([^"]*)" answers the error "([^"]*)" from (`+errorCallsPattern+`)$`, w.answerError)
	sc.Step(`^the plugin "([^"]*)" panics with "([^"]*)" in (`+callsPattern+`)$`, w.panicIn)
	sc.Step(`^the plugin "([^"]*)" never returns from (`+callsPattern+`)$`, w.blockCall)
	sc.Step(`^the plugin "([^"]*)" takes (\S+) in Register$`, w.delayRegister)
	sc.Step(`^the plugin "([^"]*)" answers no plugin from Register$`, w.answerNoPlugin)
	sc.Step(`^the plugin "([^"]*)" answers no handler from Routes$`, w.answerNoHandler)
	sc.Step(`^the plugin "([^"]*)" calls itself "([^"]*)"$`, w.claimID)
}

// givenIDCheck registers the steps that write a manifest and the ids the application reserves.
func givenIDCheck(sc *godog.ScenarioContext, w *pluginChecksWorld) {
	sc.Step(`^a manifest with the id "([^"]*)" and (a backend|only a frontend)$`, w.buildManifest)
	sc.Step(`^the application reserves the ids ((?:"[^"]*"(?:, | and )?)+)$`, w.reserveIDs)
}

// whenPluginChecks registers the steps that check the fake plugin's lifecycle or the manifest's id.
func whenPluginChecks(sc *godog.ScenarioContext, w *pluginChecksWorld) {
	sc.Step(`^the application checks the lifecycle of "([^"]*)" with a time limit of (\S+)$`, w.checkLifecycle)
	sc.Step(`^the application checks the manifest's id$`, w.checkID)
}

// thenPluginChecks registers the steps that check the findings, the dependencies, the contexts and the id check.
func thenPluginChecks(sc *godog.ScenarioContext, w *pluginChecksWorld) {
	sc.Step(`^the check gives no finding$`, w.noFinding)
	sc.Step(`^the check gives one finding, under the rule "([^"]*)"$`, w.oneFindingUnder)
	sc.Step(`^its (problem|fix) reads: (.+)$`, w.findingReads)
	sc.Step(`^the check gives these findings, in this order:$`, w.findingsInOrder)
	sc.Step(`^every Register of "([^"]*)" received dependencies built for it alone$`, w.onePluginPerCheck)
	sc.Step(`^every Start and Stop of "([^"]*)" got a context that ends within (\S+) of the call$`,
		w.contextsEndWithin)
	sc.Step(`^the id check passes$`, w.idCheckPasses)
	sc.Step(`^the id check rejects it with: (.+)$`, w.idCheckRejectsWith)
}

// initializePluginChecks gives each scenario of the plugin checks feature a world of its own and its steps.
func initializePluginChecks() func(*godog.ScenarioContext) {
	return func(sc *godog.ScenarioContext) {
		w := &pluginChecksWorld{
			endOfScenario: make(chan struct{}), hasRoutes: true, faults: map[string]func(){},
			callErrors: map[string]error{},
		}
		sc.After(w.endScenario)
		givenPluginChecks(sc, w)
		givenIDCheck(sc, w)
		whenPluginChecks(sc, w)
		thenPluginChecks(sc, w)
	}
}
