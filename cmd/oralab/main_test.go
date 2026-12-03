package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type fakeComposeRunner struct {
	calls [][]string
	run   func([]string, io.Writer, io.Writer) error
}

func (f *fakeComposeRunner) Run(_ context.Context, _ string, args []string, _ io.Reader, stdout, stderr io.Writer) error {
	f.calls = append(f.calls, append([]string(nil), args...))
	if f.run != nil {
		return f.run(args, stdout, stderr)
	}
	if len(args) >= 3 && args[0] == "container" && args[1] == "inspect" {
		_, _ = io.WriteString(stderr, "Error: No such object\n")
		return errors.New("not found")
	}
	if len(args) >= 3 && args[0] == "volume" && args[1] == "inspect" {
		_, _ = io.WriteString(stderr, "Error: no such volume\n")
		return errors.New("not found")
	}
	if containsArgument(args, "config") {
		_, _ = io.WriteString(stdout, `{"services":{"oracle":{"image":"container-registry.oracle.com/database/enterprise:19.3.0.0"}}}`)
	}
	if containsArgument(args, "ps") {
		_, _ = io.WriteString(stdout, `{"ID":"1234567890abcdef","Name":"oralab-oracle-1","Service":"oracle","State":"running","Health":"healthy","ExitCode":0}`+"\n")
	}
	return nil
}

func containsArgument(args []string, expected string) bool {
	for _, value := range args {
		if value == expected {
			return true
		}
	}
	return false
}

func testApp(root string) (app, *bytes.Buffer, *bytes.Buffer) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	return app{
		stdin:        bytes.NewBuffer(nil),
		stdout:       stdout,
		stderr:       stderr,
		getwd:        func() (string, error) { return root, nil },
		getenv:       func(string) string { return "" },
		userHomeDir:  func() (string, error) { return "", errors.New("test home directory not configured") },
		runner:       &fakeComposeRunner{},
		interactive:  func() bool { return false },
		readPassword: func() (string, error) { return "TestPassword1", nil },
	}, stdout, stderr
}

func projectFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, environmentSample), []byte("ORACLE_PWD=\nORACLE_CPUS=\nORACLE_MEMORY=\nORACLE_SHM_SIZE=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, composeFileName), embeddedComposeFile, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func initializedProjectFixture(t *testing.T) string {
	t.Helper()
	root := projectFixture(t)
	if err := os.WriteFile(filepath.Join(root, environmentFile), []byte("ORACLE_PWD='TestPassword1'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestExecPreservesNativeOracleArguments(t *testing.T) {
	root := initializedProjectFixture(t)
	a, _, stderr := testApp(root)

	if code := a.run([]string{"exec", "--", "sqlplus", "/", "as", "sysdba"}); code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
	}
	runner := a.runner.(*fakeComposeRunner)
	execCall := findComposeCall(runner.calls, "exec")
	if execCall == nil || !containsArgument(execCall, "--no-tty") || !reflect.DeepEqual(execCall[len(execCall)-5:], []string{"oracle", "sqlplus", "/", "as", "sysdba"}) {
		t.Fatalf("compose exec calls = %#v", runner.calls)
	}
}

func TestShellDisablesTTYWhenStreamsArePiped(t *testing.T) {
	root := initializedProjectFixture(t)
	a, _, stderr := testApp(root)

	if code := a.run([]string{"shell"}); code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
	}
	runner := a.runner.(*fakeComposeRunner)
	execCall := findComposeCall(runner.calls, "exec")
	if execCall == nil || !containsArgument(execCall, "--no-tty") || !slices.Contains(execCall, "sqlplus") {
		t.Fatalf("shell did not invoke piped SQL*Plus correctly: %#v", runner.calls)
	}
}

func TestNativeUtilityUsesTTYForInteractiveTerminal(t *testing.T) {
	root := initializedProjectFixture(t)
	a, _, stderr := testApp(root)
	a.interactive = func() bool { return true }
	if code := a.run([]string{"sqlplus", "/", "as", "sysdba"}); code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
	}
	runner := a.runner.(*fakeComposeRunner)
	execCall := findComposeCall(runner.calls, "exec")
	if execCall == nil || containsArgument(execCall, "--no-tty") {
		t.Fatalf("interactive call unexpectedly disabled TTY: %#v", runner.calls)
	}
}

func TestUpUsesComposeLifecycle(t *testing.T) {
	root := projectFixture(t)
	contents := "ORACLE_PWD=secret\nORACLE_CPUS=4\nORACLE_MEMORY=6g\nORACLE_SHM_SIZE=2g\n"
	if err := os.WriteFile(filepath.Join(root, environmentFile), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	a, stdout, stderr := testApp(root)

	if code := a.run([]string{"up", "--timeout", "900"}); code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
	}
	runner := a.runner.(*fakeComposeRunner)
	if !containsComposeCall(runner.calls, "up") {
		t.Fatalf("compose calls = %#v", runner.calls)
	}
	for _, expected := range []string{
		"[1/4] Checking Docker Compose and the OraLab project",
		"[2/4] Preparing Oracle image",
		"Docker will show pull progress below",
		"[3/4] Oracle container started; waiting for database readiness",
		"oralab logs --follow",
		"Oracle Database is running and ready",
	} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("progress output is missing %q:\n%s", expected, stdout.String())
		}
	}
}

func containsComposeCall(calls [][]string, command string) bool {
	return findComposeCall(calls, command) != nil
}

func findComposeCall(calls [][]string, command string) []string {
	for _, call := range calls {
		if containsArgument(call, command) && containsArgument(call, "compose") {
			return call
		}
	}
	return nil
}

func TestLifecycleCommandsReportSafeOutcomes(t *testing.T) {
	root := projectFixture(t)
	contents := "ORACLE_PWD=secret\nORACLE_CPUS=4\nORACLE_MEMORY=6g\nORACLE_SHM_SIZE=1g\n"
	if err := os.WriteFile(filepath.Join(root, environmentFile), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	a, stdout, stderr := testApp(root)

	if code := a.run([]string{"up"}); code != 0 {
		t.Fatalf("up exit code %d, stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Oracle Database is running and ready") {
		t.Fatalf("up progress output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := a.run([]string{"stop"}); code != 0 {
		t.Fatalf("stop exit code %d, stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "volume was preserved") {
		t.Fatalf("stop progress output:\n%s", stdout.String())
	}

	runner := a.runner.(*fakeComposeRunner)
	if !containsComposeCall(runner.calls, "stop") {
		t.Fatalf("Compose stop was not invoked: %#v", runner.calls)
	}
}

func TestDeprecatedAliasesRemainAvailable(t *testing.T) {
	root := projectFixture(t)
	contents := "ORACLE_PWD=secret\nORACLE_CPUS=4\nORACLE_MEMORY=6g\nORACLE_SHM_SIZE=1g\n"
	if err := os.WriteFile(filepath.Join(root, environmentFile), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	a, _, stderr := testApp(root)

	if code := a.run([]string{"start"}); code != 0 {
		t.Fatalf("start alias exit code %d, stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), `"start" is deprecated; use "up"`) {
		t.Fatalf("start deprecation warning = %q", stderr.String())
	}

	stderr.Reset()
	if code := a.run([]string{"restart"}); code != 0 {
		t.Fatalf("restart alias exit code %d, stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), `"restart" is deprecated; use "stop" followed by "up"`) {
		t.Fatalf("restart deprecation warning = %q", stderr.String())
	}
}

func TestInitWritesOnlyUserConfigurationAndNeverOverwritesEnvironment(t *testing.T) {
	root := projectFixture(t)
	a, _, stderr := testApp(root)
	if code := a.run([]string{"--project-dir", root, "init", "--cpus", "4", "--memory", "6g", "--shm", "1g"}); code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
	}
	contents, err := os.ReadFile(filepath.Join(root, environmentFile))
	if err != nil {
		t.Fatal(err)
	}
	want := "# Created by OraLab. Change the Oracle image only in compose.yaml.\nORACLE_PWD='TestPassword1'\nORACLE_SID=ORCLCDB\nORACLE_PDB=ORCLPDB1\nORACLE_CPUS=4\nORACLE_MEMORY=6g\nORACLE_SHM_SIZE=1g\nORALAB_STOP_GRACE_PERIOD=10m\n"
	if string(contents) != want {
		t.Fatalf(".env = %q, want %q", contents, want)
	}
	if strings.Contains(string(contents), "ORACLE_IMAGE") {
		t.Fatal(".env exposes the managed image")
	}
	if code := a.run([]string{"--project-dir", root, "init", "--cpus", "4", "--memory", "6g", "--shm", "1g"}); code == 0 {
		t.Fatal("init unexpectedly overwrote .env")
	}
	if !strings.Contains(stderr.String(), "refusing to overwrite") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestInitReadsPasswordFromStdin(t *testing.T) {
	root := projectFixture(t)
	a, _, stderr := testApp(root)
	a.stdin = strings.NewReader("\ufeffPipedPassword1\n")
	if code := a.run([]string{"--project-dir", root, "init", "--cpus", "2", "--memory", "4g", "--shm", "1g", "--password-stdin"}); code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
	}
	contents, err := os.ReadFile(filepath.Join(root, environmentFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), "ORACLE_PWD='PipedPassword1'\n") {
		t.Fatalf(".env does not contain piped password: %q", contents)
	}
}

func TestInitRejectsInvalidResourceArguments(t *testing.T) {
	root := projectFixture(t)
	a, _, _ := testApp(root)
	if code := a.run([]string{"--project-dir", root, "init", "--cpus", "4", "--memory", "2g", "--shm", "3g"}); code == 0 {
		t.Fatal("init accepted shared memory larger than memory")
	}
	if _, err := os.Stat(filepath.Join(root, environmentFile)); !os.IsNotExist(err) {
		t.Fatalf(".env was created after invalid init: %v", err)
	}
}

func TestInitNeverOverwritesExistingEnvironment(t *testing.T) {
	root := projectFixture(t)
	if err := os.WriteFile(filepath.Join(root, environmentFile), []byte("KEEP=yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, _, _ := testApp(root)
	if code := a.run([]string{"--project-dir", root, "init", "--cpus", "4", "--memory", "6g", "--shm", "1g"}); code == 0 {
		t.Fatal("init unexpectedly overwrote .env")
	}
	contents, err := os.ReadFile(filepath.Join(root, environmentFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "KEEP=yes\n" {
		t.Fatalf(".env changed to %q", contents)
	}
}

func TestInitInitializesEmptyDirectoryFromEmbeddedSample(t *testing.T) {
	root := t.TempDir()
	a, _, stderr := testApp(root)

	if code := a.run([]string{"--project-dir", root, "init", "--cpus", "4", "--memory", "6g", "--shm", "1g"}); code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
	}
	contents, err := os.ReadFile(filepath.Join(root, environmentSample))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(contents, embeddedEnvironmentSample) {
		t.Fatal(".env.example does not contain the embedded environment sample")
	}
	if _, err := os.Stat(filepath.Join(root, environmentFile)); err != nil {
		t.Fatalf("standalone init did not create .env: %v", err)
	}
	if !regularFile(filepath.Join(root, composeFileName)) {
		t.Fatal("standalone init did not create compose.yaml")
	}
	if !isProjectDirectory(root) {
		t.Fatal("standalone setup did not create an OraLab project directory")
	}
}

func TestSetupAliasInitializesProjectWithDeprecationWarning(t *testing.T) {
	root := t.TempDir()
	a, _, stderr := testApp(root)

	if code := a.run([]string{"--project-dir", root, "setup", "--cpus", "4", "--memory", "6g", "--shm", "1g"}); code != 0 {
		t.Fatalf("setup alias exit code %d, stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), `"setup" is deprecated; use "init"`) {
		t.Fatalf("setup deprecation warning = %q", stderr.String())
	}
	if !isProjectDirectory(root) {
		t.Fatal("setup alias did not create an OraLab project directory")
	}
}

func TestEmbeddedEnvironmentSampleMatchesRepository(t *testing.T) {
	repositorySample, err := os.ReadFile(filepath.Join("..", "..", environmentSample))
	if err != nil {
		t.Fatal(err)
	}
	normalizeLines := func(contents []byte) []byte {
		return bytes.ReplaceAll(contents, []byte("\r\n"), []byte("\n"))
	}
	if !bytes.Equal(normalizeLines(repositorySample), normalizeLines(embeddedEnvironmentSample)) {
		t.Fatal("cmd/oralab/env.example must match the repository .env.example")
	}
}

func TestProjectRequiresCompleteOraLabConfiguration(t *testing.T) {
	root := projectFixture(t)
	if isProjectDirectory(root) {
		t.Fatal("incomplete project was detected without .env")
	}
	if err := os.WriteFile(filepath.Join(root, environmentFile), []byte("ORACLE_PWD='TestPassword1'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isProjectDirectory(root) {
		t.Fatal("complete OraLab project was not detected")
	}
}

func TestInitRepairsMissingWorkspaceMarkerWithoutChangingConfiguration(t *testing.T) {
	home := t.TempDir()
	globalDir := filepath.Join(home, globalLabDirName)
	if err := os.MkdirAll(globalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	environment := []byte("ORACLE_PWD='ExistingPassword1'\n")
	if err := os.WriteFile(filepath.Join(globalDir, environmentFile), environment, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, composeFileName), embeddedComposeFile, 0o600); err != nil {
		t.Fatal(err)
	}
	a, stdout, stderr := testApp(t.TempDir())
	a.userHomeDir = func() (string, error) { return home, nil }

	if code := a.run([]string{"init"}); code != 0 {
		t.Fatalf("init repair exit code %d, stderr: %s", code, stderr.String())
	}
	got, err := os.ReadFile(filepath.Join(globalDir, environmentFile))
	if err != nil || !bytes.Equal(got, environment) {
		t.Fatalf("existing .env changed: %q, err=%v", got, err)
	}
	if !isProjectDirectory(globalDir) || !strings.Contains(stdout.String(), "Repaired") {
		t.Fatalf("workspace marker was not repaired: %q", stdout.String())
	}
}

func TestUnrelatedEnvironmentAndComposeFilesAreNotOraLabProject(t *testing.T) {
	root := t.TempDir()
	for name, contents := range map[string][]byte{
		environmentSample: []byte("APP_PORT=8080\n"),
		environmentFile:   []byte("APP_PORT=8080\n"),
		composeFileName:   []byte("services:\n  app:\n    image: example/app\n"),
	} {
		if err := os.WriteFile(filepath.Join(root, name), contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if isProjectDirectory(root) {
		t.Fatal("unrelated project was detected as an OraLab workspace")
	}
}

func TestParseLogOptions(t *testing.T) {
	options, ok := parseLogOptions([]string{"--follow", "--tail", "50", "--since", "10m", "--timestamps"})
	if !ok || !options.Follow || options.Tail != "50" || options.Since != "10m" || !options.Timestamps {
		t.Fatalf("options = %#v, ok=%v", options, ok)
	}
	defaults, ok := parseLogOptions(nil)
	if !ok || defaults.Follow || defaults.Tail != defaultLogTail {
		t.Fatalf("defaults = %#v, ok=%v", defaults, ok)
	}
}

func TestGlobalLabAutoInitializesAndWorksFromAnywhere(t *testing.T) {
	home := t.TempDir()
	randomDir := t.TempDir()
	a, stdout, stderr := testApp(randomDir)
	a.userHomeDir = func() (string, error) { return home, nil }

	if code := a.run([]string{"up"}); code != 0 {
		t.Fatalf("up exit code %d, stderr: %s", code, stderr.String())
	}

	globalDir := filepath.Join(home, globalLabDirName)
	if !isProjectDirectory(globalDir) || !regularFile(filepath.Join(globalDir, environmentFile)) || !regularFile(filepath.Join(globalDir, composeFileName)) {
		t.Fatalf("global lab directory %s was not initialized", globalDir)
	}
	if !strings.Contains(stdout.String(), "Oracle Database is running and ready") {
		t.Fatalf("up output missing readiness message:\n%s", stdout.String())
	}

	// Subsequent commands from another arbitrary directory should use the global lab.
	anotherDir := t.TempDir()
	a.getwd = func() (string, error) { return anotherDir, nil }
	stdout.Reset()
	stderr.Reset()
	if code := a.run([]string{"status"}); code != 0 {
		t.Fatalf("status from another dir exit code %d, stderr: %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := a.run([]string{"stop"}); code != 0 {
		t.Fatalf("stop from another dir exit code %d, stderr: %s", code, stderr.String())
	}
}

func TestStartAliasAutoInitializesGlobalLab(t *testing.T) {
	home := t.TempDir()
	randomDir := t.TempDir()
	a, _, stderr := testApp(randomDir)
	a.userHomeDir = func() (string, error) { return home, nil }

	if code := a.run([]string{"start"}); code != 0 {
		t.Fatalf("start exit code %d, stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), `"start" is deprecated; use "up"`) {
		t.Fatalf("missing start deprecation warning: %q", stderr.String())
	}
	globalDir := filepath.Join(home, globalLabDirName)
	if !isProjectDirectory(globalDir) {
		t.Fatalf("start did not initialize global lab at %s", globalDir)
	}
}

func TestInitFromAnyDirectoryTargetsGlobalLab(t *testing.T) {
	home := t.TempDir()
	randomDir := t.TempDir()
	a, stdout, stderr := testApp(randomDir)
	a.userHomeDir = func() (string, error) { return home, nil }

	if code := a.run([]string{"init", "--cpus", "4", "--memory", "6g", "--shm", "1g"}); code != 0 {
		t.Fatalf("init from arbitrary directory exit code %d, stderr: %s", code, stderr.String())
	}
	if regularFile(filepath.Join(randomDir, environmentFile)) {
		t.Fatalf("init polluted the current directory instead of %s", globalLabDirName)
	}
	globalDir := filepath.Join(home, globalLabDirName)
	if !isProjectDirectory(globalDir) || !regularFile(filepath.Join(globalDir, environmentFile)) {
		t.Fatalf("init did not populate global lab directory %s", globalDir)
	}
	for _, expected := range []string{
		"https://container-registry.oracle.com/",
		"docker login container-registry.oracle.com",
		"oralab up --timeout 3600",
		"oralab shell",
		"separate credentials",
	} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("init output missing %q:\n%s", expected, stdout.String())
		}
	}
}

func TestGlobalWorkspaceTakesPrecedenceOverLegacyLocalProject(t *testing.T) {
	home := t.TempDir()
	globalDir := filepath.Join(home, globalLabDirName)
	if err := os.MkdirAll(globalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string][]byte{
		environmentSample: embeddedEnvironmentSample,
		environmentFile:   []byte("ORACLE_PWD='GlobalPassword1'\n"),
		composeFileName:   embeddedComposeFile,
	} {
		if err := os.WriteFile(filepath.Join(globalDir, name), contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	localDir := initializedProjectFixture(t)
	a, _, _ := testApp(localDir)
	a.userHomeDir = func() (string, error) { return home, nil }

	resolved, err := a.resolveProjectDir("")
	if err != nil {
		t.Fatalf("resolveProjectDir failed: %v", err)
	}
	if resolved != globalDir {
		t.Fatalf("resolved = %q, want global %q", resolved, globalDir)
	}
}

func TestLegacyLocalProjectMigratesToGlobalWorkspace(t *testing.T) {
	home := t.TempDir()
	localDir := initializedProjectFixture(t)
	state := []byte("IMAGE=container-registry.oracle.com/database/enterprise:19.3.0.0\n")
	if err := os.WriteFile(filepath.Join(localDir, stateFileName), state, 0o600); err != nil {
		t.Fatal(err)
	}
	a, stdout, _ := testApp(localDir)
	a.userHomeDir = func() (string, error) { return home, nil }

	resolved, err := a.resolveProjectDir("")
	if err != nil {
		t.Fatalf("resolveProjectDir failed: %v", err)
	}
	globalDir := filepath.Join(home, globalLabDirName)
	if resolved != globalDir || !isProjectDirectory(globalDir) {
		t.Fatalf("resolved = %q, global workspace was not created at %q", resolved, globalDir)
	}
	for _, name := range []string{environmentFile, environmentSample, composeFileName, stateFileName} {
		localContents, localErr := os.ReadFile(filepath.Join(localDir, name))
		globalContents, globalErr := os.ReadFile(filepath.Join(globalDir, name))
		if localErr != nil || globalErr != nil || !bytes.Equal(localContents, globalContents) {
			t.Fatalf("%s was not copied unchanged: localErr=%v globalErr=%v", name, localErr, globalErr)
		}
	}
	if !strings.Contains(stdout.String(), "original files were left unchanged") {
		t.Fatalf("migration output = %q", stdout.String())
	}
}

func TestGlobalInitRefusesExistingManagedVolumeWithoutLeavingConfiguration(t *testing.T) {
	home := t.TempDir()
	a, _, stderr := testApp(t.TempDir())
	a.userHomeDir = func() (string, error) { return home, nil }
	passwordRead := false
	a.readPassword = func() (string, error) {
		passwordRead = true
		return "TestPassword1", nil
	}
	runner := a.runner.(*fakeComposeRunner)
	runner.run = func(args []string, output, errorOutput io.Writer) error {
		switch {
		case len(args) >= 2 && args[0] == "container" && args[1] == "inspect":
			_, _ = io.WriteString(errorOutput, "No such object")
			return errors.New("not found")
		case len(args) >= 2 && args[0] == "volume" && args[1] == "inspect":
			_, _ = io.WriteString(output, `{"dev.oralab.managed":"true"}`)
		case containsArgument(args, "config"):
			_, _ = io.WriteString(output, `{"services":{"oracle":{"image":"container-registry.oracle.com/database/enterprise:19.3.0.0"}}}`)
		}
		return nil
	}

	if code := a.run([]string{"up"}); code == 0 {
		t.Fatal("up unexpectedly initialized a second configuration for an existing volume")
	}
	globalDir := filepath.Join(home, globalLabDirName)
	if hasWorkspaceConfiguration(globalDir) {
		t.Fatalf("failed init left configuration files in %s", globalDir)
	}
	if passwordRead {
		t.Fatal("init requested a new password before detecting the existing database volume")
	}
	if !strings.Contains(stderr.String(), "Run oralab once from the existing OraLab directory") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestGlobalInitCleansUpConfigurationWhenVolumeAppearsDuringInit(t *testing.T) {
	home := t.TempDir()
	a, _, stderr := testApp(t.TempDir())
	a.userHomeDir = func() (string, error) { return home, nil }
	runner := a.runner.(*fakeComposeRunner)
	volumeInspections := 0
	runner.run = func(args []string, output, errorOutput io.Writer) error {
		switch {
		case len(args) >= 2 && args[0] == "container" && args[1] == "inspect":
			_, _ = io.WriteString(errorOutput, "No such object")
			return errors.New("not found")
		case len(args) >= 2 && args[0] == "volume" && args[1] == "inspect":
			volumeInspections++
			if volumeInspections == 1 {
				_, _ = io.WriteString(errorOutput, "No such volume")
				return errors.New("not found")
			}
			return nil
		case containsArgument(args, "config"):
			_, _ = io.WriteString(output, `{"services":{"oracle":{"image":"container-registry.oracle.com/database/enterprise:19.3.0.0"}}}`)
		}
		return nil
	}

	if code := a.run([]string{"init"}); code == 0 {
		t.Fatal("init unexpectedly succeeded after the volume appeared concurrently")
	}
	globalDir := filepath.Join(home, globalLabDirName)
	if hasWorkspaceConfiguration(globalDir) {
		t.Fatalf("failed init left configuration files in %s", globalDir)
	}
	if !strings.Contains(stderr.String(), "already exists") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}
