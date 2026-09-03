package extension_test

import (
	"archive/zip"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// buildDirectory is the only place a packaged extension may exist. It is the
// directory git ignores and the packaging target creates, so an archive
// anywhere else was written by something the build does not describe.
const buildDirectory = "dist"

// makefileAssignment matches a `NAME := value` line. The packaging target
// names every archive it writes through such a variable, which is why the
// destination can be read out of the Makefile instead of guessed.
var makefileAssignment = regexp.MustCompile(`(?m)^([A-Za-z_][A-Za-z0-9_]*)\s*:=[ \t]*(.*)$`)

// makefileReference matches a `$(NAME)` expansion inside a Makefile value.
var makefileReference = regexp.MustCompile(`\$\(([A-Za-z_][A-Za-z0-9_]*)\)`)

func TestTheVSIXAuditorAcceptsOnlyThePublishedExtensionFiles(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "arandu.vsix")
	writeVSIX(t, archive, releaseVSIXFiles())
	command := exec.Command("go", "run", "./cmd/vsix-audit", archive)
	command.Dir = rootPath(t)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("audit a release-shaped VSIX: %v\n%s", err, output)
	}
}

func TestTheVSIXAuditorRejectsAnUnbundledNodeDependency(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "arandu.vsix")
	writeVSIX(t, archive, append(releaseVSIXFiles(), "extension/node_modules/vscode-languageclient/package.json"))
	command := exec.Command("go", "run", "./cmd/vsix-audit", archive)
	command.Dir = rootPath(t)
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatal("VSIX auditor accepted an unbundled Node dependency")
	}
	if !strings.Contains(string(output), "extension/node_modules/vscode-languageclient/package.json") {
		t.Fatalf("VSIX auditor did not name the unbundled dependency:\n%s", output)
	}
}

// TestNoPackagedExtensionSitsOutsideTheBuildDirectory fails when a .vsix file
// exists anywhere but the build directory.
//
// vsce writes <name>-<version>.vsix into the working directory when it runs
// without --out, so a packaging run started by hand leaves an archive beside
// the sources. Nothing rebuilds, re-audits or deletes that copy: it keeps the
// file list of the day it was made, while it stays the archive a person is
// most likely to find and install by hand. A stale one is not a harmless
// leftover -- it can carry a file the release allowlist rejects and lack one
// the allowlist requires, which is exactly the state the auditor exists to
// stop from shipping.
func TestNoPackagedExtensionSitsOutsideTheBuildDirectory(t *testing.T) {
	root := rootPath(t)
	var stray []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", buildDirectory, "node_modules":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".vsix") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		stray = append(stray, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(stray) != 0 {
		sort.Strings(stray)
		t.Fatalf("packaged extension outside %s/: %s; delete it and rebuild with the packaging target",
			buildDirectory, strings.Join(stray, ", "))
	}
}

// TestThePackagingTargetWritesOnlyIntoTheBuildDirectory reads the Makefile and
// requires every archive it names, and every archive it tells vsce to write,
// to land in the build directory, and requires the auditor to run on one of
// them.
//
// The guard above deletes the symptom; this one closes the source. A vsce
// invocation that loses its --out silently returns to writing into the
// repository root, and an auditor pointed at anything but the archive the
// target just produced would report on a file the release does not publish.
func TestThePackagingTargetWritesOnlyIntoTheBuildDirectory(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	makefile := string(raw)

	variables := make(map[string]string)
	for _, match := range makefileAssignment.FindAllStringSubmatch(makefile, -1) {
		variables[match[1]] = match[2]
	}

	archives := 0
	for name, value := range variables {
		expanded := expandMakefile(value, variables)
		if !strings.HasSuffix(expanded, ".vsix") {
			continue
		}
		archives++
		if !strings.HasPrefix(expanded, buildDirectory+"/") {
			t.Errorf("Makefile variable %s names the archive %q outside %s/", name, expanded, buildDirectory)
		}
	}
	if archives == 0 {
		t.Fatal("Makefile names no .vsix archive, so this test proves nothing")
	}

	packagings, audits := 0, 0
	for _, line := range packagingRecipe(t, makefile) {
		fields := strings.Fields(line)
		switch {
		case strings.Contains(line, "$(VSCE) package"):
			packagings++
			destination, ok := argumentAfter(fields, "--out")
			if !ok {
				t.Errorf("packaging recipe line %q has no --out, so vsce writes into the repository root", line)
				continue
			}
			expanded := expandMakefile(destination, variables)
			if !strings.HasPrefix(expanded, buildDirectory+"/") || !strings.HasSuffix(expanded, ".vsix") {
				t.Errorf("packaging recipe line %q writes to %q, outside %s/", line, expanded, buildDirectory)
			}
		case strings.Contains(line, "./cmd/vsix-audit"):
			audits++
			audited, ok := argumentAfter(fields, "./cmd/vsix-audit")
			if !ok {
				t.Errorf("packaging recipe line %q runs the auditor on no archive", line)
				continue
			}
			expanded := expandMakefile(audited, variables)
			if !strings.HasPrefix(expanded, buildDirectory+"/") || !strings.HasSuffix(expanded, ".vsix") {
				t.Errorf("packaging recipe audits %q, which the target does not produce", expanded)
			}
		}
	}
	if packagings == 0 {
		t.Error("packaging recipe never invokes vsce, so this test proves nothing")
	}
	if audits == 0 {
		t.Error("packaging recipe never runs the release auditor on the archive it produced")
	}
}

// packagingRecipe is the command lines of the `package` target: the tab-indented
// lines that follow it, up to the next rule.
func packagingRecipe(t *testing.T, makefile string) []string {
	t.Helper()
	var recipe []string
	inside := false
	for _, line := range strings.Split(makefile, "\n") {
		if strings.HasPrefix(line, "package:") {
			inside = true
			continue
		}
		if !inside {
			continue
		}
		if !strings.HasPrefix(line, "\t") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			break
		}
		recipe = append(recipe, strings.TrimSpace(line))
	}
	if len(recipe) == 0 {
		t.Fatal("Makefile has no package recipe")
	}
	return recipe
}

// expandMakefile resolves `$(NAME)` references against the collected
// assignments. The depth bound keeps a variable that refers to itself from
// looping; an unresolved reference is left as written so the caller's prefix
// check still sees it.
func expandMakefile(value string, variables map[string]string) string {
	for range 8 {
		expanded := makefileReference.ReplaceAllStringFunc(value, func(reference string) string {
			name := makefileReference.FindStringSubmatch(reference)[1]
			if replacement, ok := variables[name]; ok {
				return replacement
			}
			return reference
		})
		if expanded == value {
			break
		}
		value = expanded
	}
	return value
}

// argumentAfter is the field following the first occurrence of want.
func argumentAfter(fields []string, want string) (string, bool) {
	for index, field := range fields {
		if field == want && index+1 < len(fields) {
			return fields[index+1], true
		}
	}
	return "", false
}

// TestThePackagedArchiveInlinesOnlyProductionDependencies requires every
// package inlined into the shipped bundle to be reachable from the manifest's
// runtime dependencies.
//
// The toolchain that builds the extension is thirty times larger than what the
// extension runs on, and a vulnerability reported against any of it fails the
// dependency audit for code the archive does not contain. Answering that with
// "it is only a build tool" is a claim, and a claim is what this test replaces:
// a build tool that leaked into the bundle would be redistributed to every
// installation, would owe a third-party notice, and would carry its advisories
// with it.
func TestThePackagedArchiveInlinesOnlyProductionDependencies(t *testing.T) {
	resolved := resolvedVersions(t)
	closure := productionClosure(t, resolved)

	development := 0
	for name := range resolved {
		if _, production := closure[name]; !production {
			development++
		}
	}
	if development == 0 {
		t.Fatal("package-lock.json pins no development-only package, so this test proves nothing")
	}

	// qs is the query parser the packaging tool reaches through its HTTP
	// client, and the advisories reported against it are why this boundary is
	// checked rather than asserted in prose. It has to stay outside the closure
	// the archive may inline; the inlined-module check below then proves it is
	// not in the archive.
	if _, production := closure["qs"]; production {
		t.Error("qs is reachable from the manifest's runtime dependencies, so the packaging tool's query parser would be redistributed")
	}

	inlined, source := archivedPackages(t), "packaged archive"
	if len(inlined) == 0 {
		inlined, source = bundledPackages(t), "built bundle"
	}
	if len(inlined) == 0 {
		t.Logf("no packaged archive and no built bundle in %s/; only the lockfile boundary was checked", buildDirectory)
		return
	}
	t.Logf("read %d inlined packages from the %s, against %d development-only packages", len(inlined), source, development)
	for _, name := range inlined {
		if _, production := closure[name]; !production {
			t.Errorf("the shipped bundle inlines %s, which no runtime dependency reaches", name)
		}
	}
}

// TestTheLockfilePinsEveryDependencyExactly requires the dependency tree to be
// reproducible from the committed lockfile alone.
//
// An audit result only means something about the tree that was audited. A
// manifest range, a lockfile entry without an integrity hash, or a root version
// that disagrees with the manifest all let a later install resolve something
// the audit never saw.
func TestTheLockfilePinsEveryDependencyExactly(t *testing.T) {
	var manifest struct {
		Version      string            `json:"version"`
		Dependencies map[string]string `json:"dependencies"`
		DevDeps      map[string]string `json:"devDependencies"`
	}
	readJSON(t, "package.json", &manifest)

	var lock struct {
		Version         string `json:"version"`
		LockfileVersion int    `json:"lockfileVersion"`
		Packages        map[string]struct {
			Version   string `json:"version"`
			Resolved  string `json:"resolved"`
			Integrity string `json:"integrity"`
			Link      bool   `json:"link"`
		} `json:"packages"`
	}
	readJSON(t, "package-lock.json", &lock)

	if lock.LockfileVersion < 3 {
		t.Errorf("package-lock.json is lockfile version %d; version 3 is what records an integrity hash for every entry", lock.LockfileVersion)
	}
	if lock.Version != manifest.Version {
		t.Errorf("package-lock.json records version %q and package.json records %q, so the lockfile describes a different release", lock.Version, manifest.Version)
	}

	for _, ranges := range []map[string]string{manifest.Dependencies, manifest.DevDeps} {
		for name, constraint := range ranges {
			if !exactVersion.MatchString(constraint) {
				t.Errorf("package.json requires %s %q, a range: a later install can resolve a version no audit has seen", name, constraint)
			}
		}
	}

	pinned := 0
	for path, pkg := range lock.Packages {
		if path == "" || pkg.Link {
			continue
		}
		pinned++
		if !exactVersion.MatchString(pkg.Version) {
			t.Errorf("package-lock.json pins %s at %q, which is not an exact version", path, pkg.Version)
		}
		if pkg.Resolved == "" {
			t.Errorf("package-lock.json gives %s no resolved location", path)
		}
		if pkg.Integrity == "" {
			t.Errorf("package-lock.json gives %s no integrity hash, so its contents are not pinned", path)
		}
	}
	if pinned == 0 {
		t.Fatal("package-lock.json pins nothing, so this test proves nothing")
	}
}

// exactVersion matches a single semantic version and nothing else: no caret,
// tilde, range, wildcard or URL.
var exactVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// archivedPackages is the set of packages inlined into the bundle inside the
// packaged archive, read from the archive rather than from the build tree so
// what is checked is what would be installed.
func archivedPackages(t *testing.T) []string {
	t.Helper()
	matches, err := filepath.Glob(rootPath(t, buildDirectory, "*.vsix"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		return nil
	}
	sort.Strings(matches)

	found := make(map[string]struct{})
	for _, path := range matches {
		archive, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		bundle := false
		for _, file := range archive.File {
			if file.Name != "extension/dist/extension.js" {
				continue
			}
			bundle = true
			reader, err := file.Open()
			if err != nil {
				archive.Close()
				t.Fatal(err)
			}
			raw, err := io.ReadAll(reader)
			reader.Close()
			if err != nil {
				archive.Close()
				t.Fatal(err)
			}
			for _, match := range bundledModule.FindAllStringSubmatch(string(raw), -1) {
				found[match[1]] = struct{}{}
			}
		}
		archive.Close()
		if !bundle {
			t.Fatalf("%s carries no extension/dist/extension.js", filepath.Base(path))
		}
	}
	return sortedKeys(found)
}

func releaseVSIXFiles() []string {
	return []string{
		"[Content_Types].xml",
		"extension.vsixmanifest",
		"extension/package.json",
		"extension/readme.md",
		"extension/changelog.md",
		"extension/LICENSE.md",
		"extension/THIRD_PARTY.md",
		"extension/dist/extension.js",
		"extension/images/aru.svg",
		"extension/images/icon.png",
		"extension/images/logo.png",
		"extension/language-configuration.json",
		"extension/syntaxes/kyse.tmLanguage.json",
		"extension/snippets/kyse.json",
	}
}

func writeVSIX(t *testing.T, path string, names []string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for _, name := range names {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
