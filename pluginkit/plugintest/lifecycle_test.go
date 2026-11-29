// SPDX-License-Identifier: Apache-2.0

package plugintest_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gopherium/framework/pluginkit"
	"github.com/gopherium/framework/pluginkit/plugintest"
)

// stepBudget is the time limit the tests hand the checks.
const stepBudget = 50 * time.Millisecond

const (
	// registerName is the name the checks give a Register.
	registerName = "Register"
	// idName is the name of the ID call on the plugin a Register answered.
	idName = "ID"
	// routesName is the name the checks give the Routes of a plugin that never started.
	routesName = "Routes before Start"
	// publicPathsName is the name the checks give the PublicPaths of a plugin that never started.
	publicPathsName = "PublicPaths before Start"
	// stopBeforeStartName is the name the checks give a Stop with no Start before it.
	stopBeforeStartName = "Stop before any Start"
	// firstStartName is the name the checks give the first Start of the Start, Stop, Start, Stop run.
	firstStartName = "the first Start"
	// firstStopName is the name the checks give the Stop after the first Start.
	firstStopName = "the first Stop"
	// secondStartName is the name the checks give the Start after the first Stop.
	secondStartName = "the second Start"
	// secondStopName is the name the checks give the Stop after the second Start.
	secondStopName = "the second Stop"
	// secondOfTwoStopsName is the name the checks give a second Stop after one Start.
	secondOfTwoStopsName = "the second of two Stops"
)

// stopNames are the names the checks give each Stop, by the count of Starts before it, then the count of Stops since.
var stopNames = [][]string{{stopBeforeStartName}, {firstStopName, secondOfTwoStopsName}, {secondStopName}}

// fault is how one call of a fake plugin breaks its promise, its zero value a call that keeps it.
type fault struct {
	// err is the error the call answers.
	err error
	// panicValue is what the call panics with, unless it is nil.
	panicValue any
	// neverReturns makes the call wait for the release of the test's calls.
	neverReturns bool
	// answersNil makes a Register answer no plugin, a Routes no handler and a PublicPaths no paths.
	answersNil bool
}

// fakeDeps is what one newDeps call built, numbered in the order of the calls.
type fakeDeps struct {
	callNumber int
}

// contextRecord is the context one Start or Stop received, with the name the checks give the call and its time.
type contextRecord struct {
	name     string
	callTime time.Time
	ctx      context.Context
}

// fakePluginFactory builds one test's fake plugins and records each call the checks make.
type fakePluginFactory struct {
	// id is the id each plugin calls itself.
	id string
	// offersRoutes makes each plugin offer Routes and PublicPaths.
	offersRoutes bool
	// faults are the faults of the calls, by the names the checks give them.
	faults map[string]fault
	// release ends the wait of every call that never returns.
	release     chan struct{}
	releaseOnce sync.Once

	mu           sync.Mutex
	newDepsCalls int
	calls        []string
	contexts     []contextRecord
}

// newFakePluginFactory returns a factory of plugins "events" that offer routes and keep every promise.
func newFakePluginFactory(t *testing.T) *fakePluginFactory {
	factory := &fakePluginFactory{
		id: "events", offersRoutes: true, faults: map[string]fault{}, release: make(chan struct{}),
	}
	t.Cleanup(factory.releaseCalls)
	return factory
}

// registration returns the registration of the plugin "events", whose Register builds a fake plugin.
func (f *fakePluginFactory) registration() pluginkit.Registration[fakeDeps, pluginkit.Plugin] {
	return pluginkit.Registration[fakeDeps, pluginkit.Plugin]{ID: "events", Register: f.register}
}

// lifecycleFindings checks the lifecycle of the factory's plugins with stepBudget.
func (f *fakePluginFactory) lifecycleFindings() []plugintest.Finding {
	return plugintest.LifecycleFindings(f.registration(), f.newDeps, stepBudget)
}

// newDeps returns the deps of one more newDeps call, numbered after the calls before it.
func (f *fakePluginFactory) newDeps() fakeDeps {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newDepsCalls++
	f.calls = append(f.calls, fmt.Sprintf("newDeps %d", f.newDepsCalls))
	return fakeDeps{callNumber: f.newDepsCalls}
}

// register records the deps it received, applies its fault and builds a fake plugin numbered by those deps.
func (f *fakePluginFactory) register(deps fakeDeps) (pluginkit.Plugin, error) {
	f.record(fmt.Sprintf("Register of deps %d", deps.callNumber))
	registerFault := f.applyFault(registerName)
	if registerFault.err != nil {
		return nil, registerFault.err
	}
	if registerFault.answersNil {
		return nil, nil
	}
	plugin := &fakePlugin{factory: f, depsNumber: deps.callNumber}
	if f.offersRoutes {
		return fakeRoutesPlugin{plugin}, nil
	}
	return plugin, nil
}

// applyFault panics or waits as the fault of the call named name says, then returns that fault for the rest of it.
func (f *fakePluginFactory) applyFault(name string) fault {
	callFault := f.faults[name]
	if callFault.panicValue != nil {
		panic(callFault.panicValue)
	}
	if callFault.neverReturns {
		<-f.release
		f.record(name + " returned after the release")
	}
	return callFault
}

// record notes one call the checks made.
func (f *fakePluginFactory) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

// recordContext notes the context the Start or Stop named name received, and the time of the call.
func (f *fakePluginFactory) recordContext(ctx context.Context, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.contexts = append(f.contexts, contextRecord{name: name, callTime: time.Now(), ctx: ctx})
}

// recordedCalls returns the calls the checks made so far, in order.
func (f *fakePluginFactory) recordedCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// recordedContexts returns the context each Start and Stop received so far, in order.
func (f *fakePluginFactory) recordedContexts() []contextRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.contexts)
}

// releaseCalls ends the wait of every call that never returns, the first time it runs.
func (f *fakePluginFactory) releaseCalls() {
	f.releaseOnce.Do(func() { close(f.release) })
}

// fakePlugin is one plugin a test's Register built, numbered by its deps and naming each Start and Stop it receives.
type fakePlugin struct {
	factory    *fakePluginFactory
	depsNumber int

	mu                  sync.Mutex
	startCount          int
	stopCountSinceStart int
}

// ID returns the id the factory's plugins call themselves, once its fault is applied.
func (p *fakePlugin) ID() string {
	p.factory.applyFault(idName)
	return p.factory.id
}

// Start answers as the fault of the first or the second Start of this plugin says.
func (p *fakePlugin) Start(ctx context.Context) error {
	return p.answerLifecycleCall(ctx, p.startName())
}

// Stop answers as the fault of the Stop after the Starts of this plugin so far says.
func (p *fakePlugin) Stop(ctx context.Context) error {
	return p.answerLifecycleCall(ctx, p.stopName())
}

// startName returns the name the checks give this plugin's next Start, counting it with no Stop since.
func (p *fakePlugin) startName() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.startCount++
	p.stopCountSinceStart = 0
	return [...]string{1: firstStartName, 2: secondStartName}[p.startCount]
}

// stopName returns the name the checks give this plugin's next Stop after its Starts and Stops so far, counting it.
func (p *fakePlugin) stopName() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	name := stopNames[p.startCount][p.stopCountSinceStart]
	p.stopCountSinceStart++
	return name
}

// answerLifecycleCall records the Start or Stop named name and its context, then answers the error of its fault.
func (p *fakePlugin) answerLifecycleCall(ctx context.Context, name string) error {
	p.recordCall(name)
	p.factory.recordContext(ctx, name)
	return p.factory.applyFault(name).err
}

// recordCall notes the call named name of this plugin.
func (p *fakePlugin) recordCall(name string) {
	p.factory.record(fmt.Sprintf("%s of plugin %d", name, p.depsNumber))
}

// fakeRoutesPlugin is a fake plugin that also offers Routes and PublicPaths.
type fakeRoutesPlugin struct {
	*fakePlugin
}

// Routes records its call and answers a handler, unless its fault breaks the promise.
func (p fakeRoutesPlugin) Routes() http.Handler {
	p.recordCall(routesName)
	if p.factory.applyFault(routesName).answersNil {
		return nil
	}
	return http.NotFoundHandler()
}

// PublicPaths records its call and answers one path, unless its fault says otherwise.
func (p fakeRoutesPlugin) PublicPaths() []string {
	p.recordCall(publicPathsName)
	if p.factory.applyFault(publicPathsName).answersNil {
		return nil
	}
	return []string{"/feed.xml"}
}

// valuePlugin is a plugin held by value that keeps every promise.
type valuePlugin struct{}

// ID returns the id of the registration that builds it.
func (valuePlugin) ID() string {
	return "events"
}

// Start starts nothing.
func (valuePlugin) Start(context.Context) error {
	return nil
}

// Stop stops nothing.
func (valuePlugin) Stop(context.Context) error {
	return nil
}

// handlerPlugin is a plugin held by value that keeps every promise and answers its handler from Routes.
type handlerPlugin struct {
	valuePlugin
	handler http.Handler
}

// Routes answers the plugin's handler.
func (p handlerPlugin) Routes() http.Handler {
	return p.handler
}

// routesLockPlugin is a plugin held by value whose Routes holds the lock PublicPaths takes until the release.
type routesLockPlugin struct {
	valuePlugin
	routesLock chan struct{}
	release    <-chan struct{}
}

// Routes takes the routes lock and holds it until the release, then answers a handler.
func (p routesLockPlugin) Routes() http.Handler {
	p.routesLock <- struct{}{}
	<-p.release
	<-p.routesLock
	return http.NotFoundHandler()
}

// PublicPaths waits for the routes lock, then answers one path.
func (p routesLockPlugin) PublicPaths() []string {
	p.routesLock <- struct{}{}
	<-p.routesLock
	return []string{"/feed.xml"}
}

// lifecycleErrorPlugin is a plugin held by value whose Start and Stop answer the errors it holds.
type lifecycleErrorPlugin struct {
	valuePlugin
	startErr error
	stopErr  error
}

// Start answers the plugin's Start error.
func (p lifecycleErrorPlugin) Start(context.Context) error {
	return p.startErr
}

// Stop answers the plugin's Stop error.
func (p lifecycleErrorPlugin) Stop(context.Context) error {
	return p.stopErr
}

// mapHandler is a handler whose type is a map.
type mapHandler map[string]string

// ServeHTTP answers nothing.
func (mapHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

// sliceHandler is a handler whose type is a slice.
type sliceHandler []string

// ServeHTTP answers nothing.
func (sliceHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

// chanHandler is a handler whose type is a channel.
type chanHandler chan string

// ServeHTTP answers nothing.
func (chanHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

// runWithFakePluginFactory runs test on a new fake plugin factory inside a synctest bubble with its own fake clock.
func runWithFakePluginFactory(t *testing.T, test func(t *testing.T, factory *fakePluginFactory)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		test(t, newFakePluginFactory(t))
	})
}

// finding returns the finding under rule with problem and fix.
func finding(rule, problem, fix string) plugintest.Finding {
	return plugintest.Finding{Rule: rule, Problem: problem, Fix: fix}
}

// registerFailureFinding returns the register finding of a Register that answered an error or panicked with problem.
func registerFailureFinding(problem string) plugintest.Finding {
	return finding("register", problem,
		"Return the plugin from Register with no error, and leave work that can fail to Start.")
}

// registerTimeFinding returns the register-time finding of a Register that did not return within the budget.
func registerTimeFinding() plugintest.Finding {
	return finding("register-time", "Register did not return within 50ms",
		"Keep Register to building the plugin, and open connections or read data in Start.")
}

// noPluginFinding returns the register finding of a Register that answered no plugin.
func noPluginFinding() plugintest.Finding {
	return finding("register", "Register answered no plugin", "Return the plugin Register builds.")
}

// routesFinding returns the routes-before-start finding with problem.
func routesFinding(problem string) plugintest.Finding {
	return finding("routes-before-start", problem,
		"Build the handler and the paths in Register, so Routes and PublicPaths answer whether or not Start ran.")
}

// stopWithoutStartFinding returns the stop-without-start finding with problem.
func stopWithoutStartFinding(problem string) plugintest.Finding {
	return finding("stop-without-start", problem,
		"Let Stop release only what Start opened, and return nil when Start never ran.")
}

// startStopAgainFinding returns the start-stop-again finding with problem.
func startStopAgainFinding(problem string) plugintest.Finding {
	return finding("start-stop-again", problem,
		"Let Start open again what Stop released, and let each call return by the time its context ends.")
}

// stopTwiceFinding returns the stop-twice finding with problem.
func stopTwiceFinding(problem string) plugintest.Finding {
	return finding("stop-twice", problem, "Let a second Stop find nothing left to release and return nil.")
}

// wantFindings checks that got holds exactly want, in order.
func wantFindings(t *testing.T, got, want []plugintest.Finding) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("findings = %+v\nwant %+v", got, want)
	}
}

// wantCalls checks that the checks made exactly want of the factory's plugins so far, in order.
func wantCalls(t *testing.T, factory *fakePluginFactory, want []string) {
	t.Helper()
	if got := factory.recordedCalls(); !slices.Equal(got, want) {
		t.Errorf("calls = %q\nwant %q", got, want)
	}
}

// callsBeforeStartStopAgain is each call the checks before start-stop-again make of plugins that keep every promise.
var callsBeforeStartStopAgain = []string{
	"newDeps 1", "Register of deps 1",
	"newDeps 2", "Register of deps 2", "Routes before Start of plugin 2",
	"newDeps 3", "Register of deps 3", "PublicPaths before Start of plugin 3",
	"newDeps 4", "Register of deps 4", "Stop before any Start of plugin 4",
}

// everyCall is each call the checks make of plugins that keep every promise, in order.
var everyCall = slices.Concat(callsBeforeStartStopAgain, []string{
	"newDeps 5", "Register of deps 5", "the first Start of plugin 5", "the first Stop of plugin 5",
	"the second Start of plugin 5", "the second Stop of plugin 5",
	"newDeps 6", "Register of deps 6", "the first Start of plugin 6", "the first Stop of plugin 6",
	"the second of two Stops of plugin 6",
})

// callsWhenEachFirstStartFails is each call the checks make of plugins whose every first Start breaks its promise.
var callsWhenEachFirstStartFails = slices.Concat(callsBeforeStartStopAgain, []string{
	"newDeps 5", "Register of deps 5", "the first Start of plugin 5",
	"newDeps 6", "Register of deps 6", "the first Start of plugin 6",
})

func TestLifecycleFindingsAnswersNilForAPluginThatKeepsEveryPromise(t *testing.T) {
	t.Parallel()

	tests := map[string]func(factory *fakePluginFactory) []plugintest.Finding{
		"a plugin with routes and public paths": func(factory *fakePluginFactory) []plugintest.Finding {
			return factory.lifecycleFindings()
		},
		"a plugin with no routes and no public paths": func(factory *fakePluginFactory) []plugintest.Finding {
			factory.offersRoutes = false
			return factory.lifecycleFindings()
		},
		"a plugin whose public paths are nil": func(factory *fakePluginFactory) []plugintest.Finding {
			factory.faults[publicPathsName] = fault{answersNil: true}
			return factory.lifecycleFindings()
		},
		"a plugin held by a pointer to its own type": func(factory *fakePluginFactory) []plugintest.Finding {
			registration := pluginkit.Registration[fakeDeps, *fakePlugin]{
				ID: "events",
				Register: func(deps fakeDeps) (*fakePlugin, error) {
					return &fakePlugin{factory: factory, depsNumber: deps.callNumber}, nil
				},
			}
			return plugintest.LifecycleFindings(registration, factory.newDeps, stepBudget)
		},
		"a plugin held by value": func(factory *fakePluginFactory) []plugintest.Finding {
			registration := pluginkit.Registration[fakeDeps, valuePlugin]{
				ID:       "events",
				Register: func(fakeDeps) (valuePlugin, error) { return valuePlugin{}, nil },
			}
			return plugintest.LifecycleFindings(registration, factory.newDeps, stepBudget)
		},
	}
	for name, lifecycleFindings := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
				if findings := lifecycleFindings(factory); findings != nil {
					t.Errorf("findings = %+v, want nil", findings)
				}
			})
		})
	}
}

func TestLifecycleFindingsGivesOnlyTheFindingOfARegisterThatBreaksAPromise(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		breakPromise func(factory *fakePluginFactory)
		want         plugintest.Finding
	}{
		"an error": {
			func(factory *fakePluginFactory) { factory.faults[registerName] = fault{err: errors.New("no database")} },
			registerFailureFinding("Register answered the error: no database"),
		},
		"a panic": {
			func(factory *fakePluginFactory) { factory.faults[registerName] = fault{panicValue: "boom"} },
			registerFailureFinding("Register panicked: boom"),
		},
		"a panic in the ID of what it answered": {
			func(factory *fakePluginFactory) { factory.faults[idName] = fault{panicValue: "no id"} },
			registerFailureFinding("Register panicked: no id"),
		},
		"no plugin": {
			func(factory *fakePluginFactory) { factory.faults[registerName] = fault{answersNil: true} },
			noPluginFinding(),
		},
		"a plugin that calls itself by another id": {
			func(factory *fakePluginFactory) { factory.id = "news" },
			finding("register", `Register answered a plugin that calls itself "news", not "events"`,
				`Make ID return "events", the id in plugin.json.`),
		},
		"a plugin that calls itself by no id": {
			func(factory *fakePluginFactory) { factory.id = "" },
			finding("register", `Register answered a plugin that calls itself "", not "events"`,
				`Make ID return "events", the id in plugin.json.`),
		},
		"no return": {
			func(factory *fakePluginFactory) { factory.faults[registerName] = fault{neverReturns: true} },
			registerTimeFinding(),
		},
		"no return from the ID of what it answered": {
			func(factory *fakePluginFactory) { factory.faults[idName] = fault{neverReturns: true} },
			registerTimeFinding(),
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
				tc.breakPromise(factory)

				findings := factory.lifecycleFindings()

				wantFindings(t, findings, []plugintest.Finding{tc.want})
				wantCalls(t, factory, []string{"newDeps 1", "Register of deps 1"})
			})
		})
	}
}

func TestLifecycleFindingsGivesNoPluginForANilPointerOfThePluginsOwnType(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		registration := pluginkit.Registration[fakeDeps, *fakePlugin]{
			ID:       "events",
			Register: func(fakeDeps) (*fakePlugin, error) { return nil, nil },
		}

		findings := plugintest.LifecycleFindings(registration, factory.newDeps, stepBudget)

		wantFindings(t, findings, []plugintest.Finding{noPluginFinding()})
		wantCalls(t, factory, []string{"newDeps 1"})
	})
}

// callCase is one way a call after Register breaks its promise, with the one finding it gives.
type callCase struct {
	callName  string
	callFault fault
	want      plugintest.Finding
}

// panicAndNoReturnCases returns the cases of callName panicking and never returning, with their findings.
func panicAndNoReturnCases(callName string, findingOf func(problem string) plugintest.Finding) map[string]callCase {
	return map[string]callCase{
		callName + " panics": {callName, fault{panicValue: "boom"}, findingOf(callName + " panicked: boom")},
		callName + " never returns": {
			callName, fault{neverReturns: true}, findingOf(callName + " did not return within 50ms"),
		},
	}
}

// failureCases returns the cases of callName answering an error, panicking and never returning, with their findings.
func failureCases(callName string, findingOf func(problem string) plugintest.Finding) map[string]callCase {
	cases := panicAndNoReturnCases(callName, findingOf)
	cases[callName+" answers an error"] = callCase{
		callName, fault{err: errors.New("not ready")}, findingOf(callName + " answered the error: not ready"),
	}
	return cases
}

// wantOneFindingForEachCase checks that the fault of each case, alone, gives the case's finding alone.
func wantOneFindingForEachCase(t *testing.T, cases map[string]callCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
				factory.faults[tc.callName] = tc.callFault

				findings := factory.lifecycleFindings()

				wantFindings(t, findings, []plugintest.Finding{tc.want})
			})
		})
	}
}

func TestLifecycleFindingsNamesABrokenPromiseOfRoutesOrPublicPathsBeforeStartUnderItsRule(t *testing.T) {
	t.Parallel()

	cases := map[string]callCase{
		"Routes answers no handler": {
			routesName, fault{answersNil: true}, routesFinding("Routes before Start answered no handler"),
		},
	}
	maps.Copy(cases, panicAndNoReturnCases(routesName, routesFinding))
	maps.Copy(cases, panicAndNoReturnCases(publicPathsName, routesFinding))
	wantOneFindingForEachCase(t, cases)
}

func TestLifecycleFindingsNamesABrokenPromiseOfAStopBeforeAnyStartUnderItsRule(t *testing.T) {
	t.Parallel()

	wantOneFindingForEachCase(t, failureCases(stopBeforeStartName, stopWithoutStartFinding))
}

func TestLifecycleFindingsNamesABrokenPromiseOfEachStartAndStopOfTheRunUnderItsRule(t *testing.T) {
	t.Parallel()

	cases := map[string]callCase{}
	for _, callName := range []string{firstStartName, firstStopName, secondStartName, secondStopName} {
		maps.Copy(cases, failureCases(callName, startStopAgainFinding))
	}
	wantOneFindingForEachCase(t, cases)
}

func TestLifecycleFindingsNamesABrokenPromiseOfASecondStopAfterOneStartUnderItsRule(t *testing.T) {
	t.Parallel()

	wantOneFindingForEachCase(t, failureCases(secondOfTwoStopsName, stopTwiceFinding))
}

func TestLifecycleFindingsNamesAStartOrAStopThatFailsOnlyBeforeASecondStopUnderStartStopAgain(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		stopTwicePlugin lifecycleErrorPlugin
		want            plugintest.Finding
	}{
		"a Start": {
			lifecycleErrorPlugin{startErr: errors.New("port in use")},
			startStopAgainFinding("the first Start answered the error: port in use"),
		},
		"a Stop": {
			lifecycleErrorPlugin{stopErr: errors.New("already closed")},
			startStopAgainFinding("the first Stop answered the error: already closed"),
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
				registration := pluginkit.Registration[fakeDeps, pluginkit.Plugin]{
					ID: "events",
					Register: func(deps fakeDeps) (pluginkit.Plugin, error) {
						if deps.callNumber == 6 {
							return tc.stopTwicePlugin, nil
						}
						return factory.register(deps)
					},
				}

				findings := plugintest.LifecycleFindings(registration, factory.newDeps, stepBudget)

				wantFindings(t, findings, []plugintest.Finding{tc.want})
			})
		})
	}
}

func TestLifecycleFindingsGivesNoHandlerForARoutesThatAnswersANilFunctionMapSliceOrChannel(t *testing.T) {
	t.Parallel()

	tests := map[string]http.Handler{
		"a nil function": http.HandlerFunc(nil),
		"a nil map":      mapHandler(nil),
		"a nil slice":    sliceHandler(nil),
		"a nil channel":  chanHandler(nil),
	}
	for name, handler := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
				registration := pluginkit.Registration[fakeDeps, handlerPlugin]{
					ID:       "events",
					Register: func(fakeDeps) (handlerPlugin, error) { return handlerPlugin{handler: handler}, nil },
				}

				findings := plugintest.LifecycleFindings(registration, factory.newDeps, stepBudget)

				wantFindings(t, findings, []plugintest.Finding{routesFinding("Routes before Start answered no handler")})
			})
		})
	}
}

func TestLifecycleFindingsRunsEachCheckOnAPluginOfItsOwnFromDepsOfItsOwn(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		breakPromise func(factory *fakePluginFactory)
		want         []string
	}{
		"a plugin that keeps every promise": {func(*fakePluginFactory) {}, everyCall},
		"a plugin whose Routes never returns": {
			func(factory *fakePluginFactory) { factory.faults[routesName] = fault{neverReturns: true} }, everyCall,
		},
		"a plugin whose first Stop answers an error": {
			func(factory *fakePluginFactory) {
				factory.faults[firstStopName] = fault{err: errors.New("already closed")}
			},
			slices.Concat(callsBeforeStartStopAgain, []string{
				"newDeps 5", "Register of deps 5", "the first Start of plugin 5", "the first Stop of plugin 5",
				"newDeps 6", "Register of deps 6", "the first Start of plugin 6", "the first Stop of plugin 6",
			}),
		},
		"a plugin whose first Start panics": {
			func(factory *fakePluginFactory) { factory.faults[firstStartName] = fault{panicValue: "boom"} },
			callsWhenEachFirstStartFails,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
				tc.breakPromise(factory)

				factory.lifecycleFindings()

				wantCalls(t, factory, tc.want)
			})
		})
	}
}

func TestLifecycleFindingsKeepsOneBrokenPromiseFromHidingAnother(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		factory.faults[routesName] = fault{answersNil: true}
		factory.faults[publicPathsName] = fault{panicValue: "boom"}
		factory.faults[stopBeforeStartName] = fault{err: errors.New("nothing to close")}
		factory.faults[secondStartName] = fault{err: errors.New("already started")}
		factory.faults[secondOfTwoStopsName] = fault{err: errors.New("already closed")}

		findings := factory.lifecycleFindings()

		wantFindings(t, findings, []plugintest.Finding{
			routesFinding("Routes before Start answered no handler"),
			routesFinding("PublicPaths before Start panicked: boom"),
			stopWithoutStartFinding("Stop before any Start answered the error: nothing to close"),
			startStopAgainFinding("the second Start answered the error: already started"),
			stopTwiceFinding("the second of two Stops answered the error: already closed"),
		})
	})
}

func TestLifecycleFindingsCutsACallThatNeverReturnsAtTheStepBudgetAndRunsTheLaterChecks(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		factory.faults[routesName] = fault{neverReturns: true}
		factory.faults[firstStartName] = fault{neverReturns: true}
		callTime := time.Now()

		findings := factory.lifecycleFindings()

		if waitTime := time.Since(callTime); waitTime != 3*stepBudget {
			t.Errorf("the checks took %v, want three step budgets of %v", waitTime, stepBudget)
		}
		wantFindings(t, findings, []plugintest.Finding{
			routesFinding("Routes before Start did not return within 50ms"),
			startStopAgainFinding("the first Start did not return within 50ms"),
		})
		wantCalls(t, factory, callsWhenEachFirstStartFails)
	})
}

func TestLifecycleFindingsChecksPublicPathsOnAPluginOfItsOwnWhileARoutesThatNeverReturnsHoldsItsLock(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		registration := pluginkit.Registration[fakeDeps, routesLockPlugin]{
			ID: "events",
			Register: func(fakeDeps) (routesLockPlugin, error) {
				return routesLockPlugin{routesLock: make(chan struct{}, 1), release: factory.release}, nil
			},
		}

		findings := plugintest.LifecycleFindings(registration, factory.newDeps, stepBudget)

		wantFindings(t, findings, []plugintest.Finding{routesFinding("Routes before Start did not return within 50ms")})
	})
}

func TestLifecycleFindingsNeverBlocksACallThatReturnsAfterItsCheckEnded(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		factory.faults[firstStartName] = fault{neverReturns: true}
		findings := factory.lifecycleFindings()

		factory.releaseCalls()
		synctest.Wait()

		wantFindings(t, findings, []plugintest.Finding{
			startStopAgainFinding("the first Start did not return within 50ms"),
		})
		wantCalls(t, factory, append(slices.Clone(callsWhenEachFirstStartFails),
			"the first Start returned after the release", "the first Start returned after the release"))
	})
}

func TestLifecycleFindingsHandsEachStartAndStopAContextOfItsOwnThatEndsAtTheStepBudget(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		factory.lifecycleFindings()

		records := factory.recordedContexts()
		names := []string{}
		for i, record := range records {
			names = append(names, record.name)
			wantBudgetContext(t, record)
			for _, earlierRecord := range records[:i] {
				if earlierRecord.ctx == record.ctx {
					t.Errorf("%s got the context of %s, want one of its own", record.name, earlierRecord.name)
				}
			}
		}
		if want := []string{
			stopBeforeStartName, firstStartName, firstStopName, secondStartName, secondStopName,
			firstStartName, firstStopName, secondOfTwoStopsName,
		}; !slices.Equal(names, want) {
			t.Errorf("calls with a context = %q, want %q", names, want)
		}
	})
}

// wantBudgetContext checks that record's context ends within stepBudget of its call and was cancelled once it returned.
func wantBudgetContext(t *testing.T, record contextRecord) {
	t.Helper()
	deadline, hasDeadline := record.ctx.Deadline()
	if !hasDeadline {
		t.Errorf("%s got a context with no deadline, want one at the step budget", record.name)
	}
	if deadline.After(record.callTime.Add(stepBudget)) {
		t.Errorf("%s got a context ending at %v, want no later than %v", record.name, deadline,
			record.callTime.Add(stepBudget))
	}
	if !deadline.After(record.callTime) {
		t.Errorf("%s got a context that ended at %v, before its call at %v", record.name, deadline, record.callTime)
	}
	if err := record.ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Errorf("%s's context ended with %v, want it cancelled once the call returned", record.name, err)
	}
}

func TestLifecycleFindingsEndsAtARegisterThatBreaksAPromiseForALaterCheck(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		factory.faults[routesName] = fault{answersNil: true}
		registration := pluginkit.Registration[fakeDeps, pluginkit.Plugin]{
			ID: "events",
			Register: func(deps fakeDeps) (pluginkit.Plugin, error) {
				if deps.callNumber == 3 {
					return nil, errors.New("no database")
				}
				return factory.register(deps)
			},
		}

		findings := plugintest.LifecycleFindings(registration, factory.newDeps, stepBudget)

		wantFindings(t, findings, []plugintest.Finding{
			routesFinding("Routes before Start answered no handler"),
			registerFailureFinding("Register answered the error: no database"),
		})
		wantCalls(t, factory, everyCall[:6])
	})
}

func TestLifecycleFindingsLetsAPanicWhileBuildingDepsReachTheCaller(t *testing.T) {
	t.Parallel()

	runWithFakePluginFactory(t, func(t *testing.T, factory *fakePluginFactory) {
		newDeps := func() fakeDeps {
			deps := factory.newDeps()
			if deps.callNumber == 2 {
				panic("no settings for events")
			}
			return deps
		}

		defer func() {
			if got := recover(); got != "no settings for events" {
				t.Errorf("the panic = %v, want the one newDeps raised", got)
			}
			wantCalls(t, factory, everyCall[:3])
		}()
		plugintest.LifecycleFindings(factory.registration(), newDeps, stepBudget)
		t.Error("LifecycleFindings returned, want the panic of newDeps to reach the caller")
	})
}
