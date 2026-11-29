// SPDX-License-Identifier: Apache-2.0

// Package wire reads plugin manifests and writes wiring, plus optional registry, screens map, index and package.json.
package wire

import (
	"errors"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Config parameterizes generation for the consuming application.
type Config struct {
	SDKImport    string
	FrontendSDK  string
	GoWiringPath string
	TSWiringPath string
	License      string
	TSLicense    string
	Roots        []string

	GoRegistryPath    string
	GoRegistryPackage string

	// PackageJSONPath is the optional slash path of a package.json depending on each plugin package, listed in pluginwire.
	PackageJSONPath string

	// TSScreensPath is the optional slash path of a generated TypeScript map from each plugin id to its screens import.
	TSScreensPath string

	// RegistrationList makes each generated Go file list every backend plugin's id and Register in place of its function.
	RegistrationList bool

	// ManifestIndexPath is the optional slash path of a generated JSON list of every manifest, in wiring order.
	ManifestIndexPath string

	// Reserved lists ids no plugin may take.
	Reserved []string
}

// roots returns the plugin root directories scanned in order, defaulting to plugins.
func (c Config) roots() []string {
	if len(c.Roots) == 0 {
		return []string{"plugins"}
	}
	return c.Roots
}

// tsLicense returns the license for the TypeScript wiring file.
func (c Config) tsLicense() string {
	if c.TSLicense != "" {
		return c.TSLicense
	}
	return c.License
}

// validateConfig checks that every Config field is set.
func validateConfig(cfg Config) error {
	if cfg.SDKImport == "" || cfg.FrontendSDK == "" || cfg.GoWiringPath == "" ||
		cfg.TSWiringPath == "" || cfg.License == "" {
		return errors.New("wire: every Config field is required")
	}
	if (cfg.GoRegistryPath == "") != (cfg.GoRegistryPackage == "") {
		return errors.New("wire: GoRegistryPath and GoRegistryPackage are required together")
	}
	return nil
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// loadManifests loads and validates the plugin manifest in each subdirectory of dir.
func loadManifests(dir string) ([]manifest, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("pluginwire: reading plugins directory: %w", err)
	}
	manifests := make([]manifest, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name(), "plugin.json")
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("pluginwire: %s: %w", path, err)
		}
		m, err := parseManifest(data)
		if err != nil {
			return nil, fmt.Errorf("pluginwire: %s: %w", path, err)
		}
		if err := validate(m, entry.Name()); err != nil {
			return nil, fmt.Errorf("pluginwire: %s: %w", path, err)
		}
		manifests = append(manifests, m)
	}
	return manifests, nil
}

// goOwned are the names an import alias of the generated Go wiring cannot take, beside the Go keywords.
var goOwned = map[string]bool{
	"errors": true, "fmt": true, "sdk": true, "deps": true, "plugins": true, "failed": true, "err": true,
	"make": true, "append": true, "nil": true, "error": true, "init": true, "main": true,
}

// tsOwned are the names an import alias of the generated TypeScript wiring cannot take.
var tsOwned = map[string]bool{
	"await": true, "break": true, "case": true, "catch": true, "class": true, "const": true, "continue": true,
	"debugger": true, "default": true, "delete": true, "do": true, "else": true, "enum": true, "export": true,
	"extends": true, "false": true, "finally": true, "for": true, "function": true, "if": true, "import": true,
	"in": true, "instanceof": true, "new": true, "null": true, "return": true, "super": true, "switch": true,
	"this": true, "throw": true, "true": true, "try": true, "typeof": true, "var": true, "void": true,
	"while": true, "with": true, "yield": true, "implements": true, "interface": true, "let": true,
	"package": true, "private": true, "protected": true, "public": true, "static": true, "eval": true,
	"arguments": true, "plugins": true,
}

// collidesWithGoWiring reports whether id is a Go keyword or a name the generated Go wiring uses.
func collidesWithGoWiring(id string) bool {
	return token.IsKeyword(id) || goOwned[id]
}

// CheckID rejects an id the application reserves or one an import alias of the generated wiring cannot take.
func CheckID(m Manifest, reserved []string) error {
	switch {
	case slices.Contains(reserved, m.ID):
		return fmt.Errorf("id %q is reserved", m.ID)
	case m.Backend != "" && collidesWithGoWiring(m.ID):
		return fmt.Errorf("id %q collides with the generated Go wiring", m.ID)
	case m.Frontend != "" && tsOwned[m.ID]:
		return fmt.Errorf("id %q collides with the generated TypeScript wiring", m.ID)
	}
	return nil
}

// loadRoots loads the manifests under every root in order, rejecting a reserved id or one present in two roots.
func loadRoots(dir string, roots, reserved []string) ([]manifest, error) {
	var manifests []manifest
	seen := make(map[string]string, len(roots))
	for _, pluginRoot := range roots {
		loaded, err := loadManifests(filepath.Join(dir, pluginRoot))
		if err != nil {
			return nil, err
		}
		for _, m := range loaded {
			if previous, ok := seen[m.ID]; ok {
				return nil, fmt.Errorf("pluginwire: plugin %s appears under %s and %s", m.ID, previous, pluginRoot)
			}
			if err := CheckID(Manifest(m), reserved); err != nil {
				return nil, fmt.Errorf("pluginwire: %s: %w", filepath.Join(dir, pluginRoot, m.ID, "plugin.json"), err)
			}
			seen[m.ID] = pluginRoot
		}
		manifests = append(manifests, loaded...)
	}
	return manifests, nil
}

// validate checks that manifest m has a well-formed id matching dir, a name, a backend or frontend and a sound shape.
func validate(m manifest, dir string) error {
	if !idPattern.MatchString(m.ID) {
		return fmt.Errorf("id %q must match %s", m.ID, idPattern)
	}
	if m.ID != dir {
		return fmt.Errorf("id %q does not match directory %q", m.ID, dir)
	}
	if m.Name == "" {
		return errors.New("name is required")
	}
	if m.Backend == "" && m.Frontend == "" {
		return errors.New("at least one of backend or frontend is required")
	}
	return checkShape(m)
}

// goName returns id as a valid Go identifier.
func goName(id string) string {
	return strings.ReplaceAll(id, "-", "_")
}

// generatedHeader renders the SPDX and generated-code header for license.
func generatedHeader(license string) string {
	return "// SPDX-License-Identifier: " + license + "\n\n" +
		"// Code generated by pluginwire. DO NOT EDIT.\n\n"
}

// generateGo renders the generated Go plugin-wiring file.
func generateGo(cfg Config, manifests []manifest) []byte {
	if cfg.RegistrationList {
		return renderRegistrationList(cfg, manifests, listTarget{pkg: "main", name: "pluginRegistrations"})
	}
	doc := "// registerPlugins registers every compiled plugin, answering the ones that registered and an error naming " +
		"each failure.\n"
	return renderRegistration(cfg, manifests, "main", doc, "registerPlugins")
}

// generateRegistry renders the generated importable plugin registry file.
func generateRegistry(cfg Config, manifests []manifest) []byte {
	if cfg.RegistrationList {
		return renderRegistrationList(cfg, manifests, listTarget{pkg: cfg.GoRegistryPackage, name: "Registrations"})
	}
	doc := "// All registers every plugin, answering the ones that registered and an error naming each failure.\n"
	return renderRegistration(cfg, manifests, cfg.GoRegistryPackage, doc, "All")
}

// pluginkitImport is the import path of the package that declares Registration.
const pluginkitImport = "github.com/gopherium/framework/pluginkit"

// registrationEntry is one entry of a generated registration list, formatted with a plugin's id and import name.
const registrationEntry = `	{ID: %q, Register: func(deps sdk.Deps) (sdk.Plugin, error) {
		plugin, err := %s.Register(deps)
		if err != nil {
			return nil, err
		}
		return plugin, nil
	}},
`

// listTarget is the package and the variable name of one generated registration list.
type listTarget struct {
	pkg, name string
}

// renderRegistrationList renders one Go file holding target's variable, a list of every backend plugin's Register.
func renderRegistrationList(cfg Config, manifests []manifest, target listTarget) []byte {
	backends := slices.DeleteFunc(slices.Clone(manifests), func(m manifest) bool { return m.Backend == "" })
	var b strings.Builder
	b.WriteString(generatedHeader(cfg.License))
	fmt.Fprintf(&b, "package %s\n\nimport (\n", target.pkg)
	byPath := slices.SortedStableFunc(slices.Values(backends), func(a, b manifest) int {
		return strings.Compare(a.Backend, b.Backend)
	})
	for _, m := range byPath {
		fmt.Fprintf(&b, "\t%s %q\n", goName(m.ID), m.Backend)
	}
	if len(backends) > 0 {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\tpluginKit %q\n\n\tsdk %q\n)\n\n", pluginkitImport, cfg.SDKImport)
	fmt.Fprintf(&b, "// %s lists every compiled backend plugin's manifest id and Register function, "+
		"in wiring order.\n", target.name)
	fmt.Fprintf(&b, "var %s = []pluginKit.Registration[sdk.Deps, sdk.Plugin]{", target.name)
	if len(backends) == 0 {
		b.WriteString("}\n")
		return []byte(b.String())
	}
	b.WriteString("\n")
	for _, m := range backends {
		fmt.Fprintf(&b, registrationEntry, m.ID, goName(m.ID))
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

// renderRegistration renders one Go file registering every backend plugin through the named function.
func renderRegistration(cfg Config, manifests []manifest, pkg, doc, funcName string) []byte {
	backends := make([]manifest, 0, len(manifests))
	for _, m := range manifests {
		if m.Backend != "" {
			backends = append(backends, m)
		}
	}

	var b strings.Builder
	b.WriteString(generatedHeader(cfg.License))
	fmt.Fprintf(&b, "package %s\n\nimport (\n", pkg)
	if len(backends) > 0 {
		b.WriteString("\t\"errors\"\n\t\"fmt\"\n\n")
	}
	for _, m := range backends {
		fmt.Fprintf(&b, "\t%s %q\n", goName(m.ID), m.Backend)
	}
	if len(backends) > 0 {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\tsdk %q\n)\n\n", cfg.SDKImport)
	b.WriteString(doc)
	if len(backends) == 0 {
		fmt.Fprintf(&b, "func %s(_ sdk.Deps) ([]sdk.Plugin, error) {\n\treturn []sdk.Plugin{}, nil\n}\n", funcName)
		return []byte(b.String())
	}
	fmt.Fprintf(
		&b,
		"func %s(deps sdk.Deps) ([]sdk.Plugin, error) {\n\tplugins := make([]sdk.Plugin, 0, %d)\n\tvar failed []error\n",
		funcName,
		len(backends),
	)
	for _, m := range backends {
		name := goName(m.ID)
		fmt.Fprintf(
			&b,
			"\t%sPlugin, err := %s.Register(deps)\n\tif err != nil {\n"+
				"\t\tfailed = append(failed, fmt.Errorf(\"plugin %s: %%w\", err))\n\t} else {\n"+
				"\t\tplugins = append(plugins, %sPlugin)\n\t}\n",
			name,
			name,
			m.ID,
			name,
		)
	}
	b.WriteString("\treturn plugins, errors.Join(failed...)\n}\n")
	return []byte(b.String())
}

// withFrontend returns the manifests that name a frontend, in order.
func withFrontend(manifests []manifest) []manifest {
	return slices.DeleteFunc(slices.Clone(manifests), func(m manifest) bool { return m.Frontend == "" })
}

// generateTS renders the generated TypeScript plugin-wiring file.
func generateTS(cfg Config, manifests []manifest) []byte {
	frontends := withFrontend(manifests)

	var b strings.Builder
	b.WriteString(generatedHeader(cfg.tsLicense()))
	fmt.Fprintf(&b, "import type { FrontendPlugin } from '%s'\n", cfg.FrontendSDK)
	names := make([]string, 0, len(frontends))
	for _, m := range frontends {
		name := goName(m.ID)
		names = append(names, name)
		fmt.Fprintf(&b, "import { plugin as %s } from '%s'\n", name, m.Frontend)
	}
	fmt.Fprintf(&b, "\nexport const plugins: FrontendPlugin[] = [%s]\n", strings.Join(names, ", "))
	return []byte(b.String())
}

// jsString returns s as a double-quoted JavaScript string literal, its markup characters left readable.
func jsString(s string) string {
	quoted, _ := encodeJSON(s, "")
	return strings.TrimSuffix(string(quoted), "\n")
}

// generateScreens renders the generated TypeScript map from each plugin id to a lazy import of its screens module.
func generateScreens(cfg Config, manifests []manifest) []byte {
	var lines strings.Builder
	for _, m := range manifests {
		if m.Screens != "" {
			fmt.Fprintf(&lines, "\t%s: () => import(%s),\n", jsString(m.ID), jsString(m.Screens))
		}
	}
	body := "{}"
	if lines.Len() > 0 {
		body = "{\n" + lines.String() + "}"
	}
	return []byte(generatedHeader(cfg.tsLicense()) +
		"export const screens: Readonly<Record<string, () => Promise<unknown>>> = " + body + "\n")
}

// output is one file Run writes, its slash path under the root and its contents.
type output struct {
	path string
	data []byte
}

// outputs renders every file Run writes per cfg.
func outputs(root string, cfg Config, manifests []manifest) ([]output, error) {
	files := []output{
		{path: cfg.GoWiringPath, data: generateGo(cfg, manifests)},
		{path: cfg.TSWiringPath, data: generateTS(cfg, manifests)},
	}
	if cfg.GoRegistryPath != "" {
		files = append(files, output{path: cfg.GoRegistryPath, data: generateRegistry(cfg, manifests)})
	}
	if cfg.TSScreensPath != "" {
		files = append(files, output{path: cfg.TSScreensPath, data: generateScreens(cfg, manifests)})
	}
	if cfg.ManifestIndexPath != "" {
		index, err := generateIndex(manifests)
		if err != nil {
			return nil, fmt.Errorf("pluginwire: %s: %w", cfg.ManifestIndexPath, err)
		}
		files = append(files, output{path: cfg.ManifestIndexPath, data: index})
	}
	if cfg.PackageJSONPath == "" {
		return files, nil
	}
	packageJSON, err := syncedPackageJSON(filepath.Join(root, filepath.FromSlash(cfg.PackageJSONPath)), manifests)
	if err != nil {
		return nil, err
	}
	return append(files, output{path: cfg.PackageJSONPath, data: packageJSON}), nil
}

// Run writes the Go and TypeScript wiring and any optional registry, screens map, index and package.json from root.
func Run(root string, cfg Config) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	manifests, err := loadRoots(root, cfg.roots(), cfg.Reserved)
	if err != nil {
		return err
	}
	files, err := outputs(root, cfg, manifests)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(file.path)), file.data, 0o644); err != nil {
			return fmt.Errorf("pluginwire: %w", err)
		}
	}
	return nil
}
