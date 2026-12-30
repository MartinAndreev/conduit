package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	plugindocs "github.com/MartinAndreev/conduit/docs/plugins"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/panelbundle"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/scaffold"
)

const (
	pluginUsage = "Usage: conduit plugin <new|check|dev|docs|list|install|update|remove|logs> [flags]"
	// pluginFetchTimeout is a little more than the daemon needs to give up on git.
	pluginFetchTimeout = 5 * time.Minute
	pluginLogInterval  = time.Second

	approveInApp = "Allow it in Conduit: Settings -> Plugins. Only a person can do that, in the app."
)

func (c cliDeps) pluginCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, pluginUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	commands := map[string]func(context.Context, []string) int{
		"new": c.pluginNew, "check": c.pluginCheck, "dev": c.pluginDev, "docs": c.pluginDocs, "list": c.pluginList,
		"install": c.pluginInstall, "update": c.pluginUpdate, "remove": c.pluginRemove, "logs": c.pluginLogs,
	}
	command, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(c.stderr, "unsupported plugin command: %s\n%s\n", args[0], pluginUsage)
		return 2
	}
	return command(ctx, args[1:])
}

// pluginFlags reads flags before and after the arguments. The code is -1 when
// the command should go on.
func (c cliDeps) pluginFlags(name, arguments string, args []string, least, most int, define func(*flag.FlagSet)) ([]string, int) {
	fs := flag.NewFlagSet("conduit plugin "+name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	fs.Usage = func() {
		fmt.Fprintf(c.stderr, "Usage: conduit plugin %s %s\n", name, arguments)
		fs.PrintDefaults()
	}
	if define != nil {
		define(fs)
	}
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, 0
			}
			return nil, 2
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(positional) < least || len(positional) > most {
		fs.Usage()
		return nil, 2
	}
	return positional, -1
}

func (c cliDeps) pluginFailed(err error) int {
	var refused *daemonclient.APIError
	if errors.As(err, &refused) {
		fmt.Fprintf(c.stderr, "%s (%s)\n", refused.Message, refused.Code)
		return 1
	}
	fmt.Fprintln(c.stderr, err)
	return 1
}

// pluginDaemon connects to the daemon that runs. Plugins live in it, so the
// commands do not work without it.
func (c cliDeps) pluginDaemon(ctx context.Context) (*daemonclient.Client, error) {
	home, err := c.homeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	client, err := connectTUIDaemon(ctx, home, false)
	if err != nil {
		return nil, fmt.Errorf("Conduit is not running; open the app or run 'conduit daemon' first: %w", err)
	}
	return client.WithTimeout(pluginFetchTimeout), nil
}

// withPluginDaemon runs one command against the daemon and prints its error.
func (c cliDeps) withPluginDaemon(ctx context.Context, run func(*daemonclient.Client) error) int {
	client, err := c.pluginDaemon(ctx)
	if err != nil {
		return c.pluginFailed(err)
	}
	defer client.Close()
	err = run(client)
	if unknownToDaemon(err) {
		if health, healthErr := client.Health(ctx); healthErr == nil {
			err = fmt.Errorf("the Conduit that runs at %s does not know this command. It has version %s and this program %s; update and restart the older one",
				client.RuntimeInfo().HTTPURL, health.Version, buildinfo.Version())
		}
	}
	if err != nil {
		return c.pluginFailed(err)
	}
	return 0
}

// unknownToDaemon reports an address that the daemon does not have. It then
// answers without an error code of its own.
func unknownToDaemon(err error) bool {
	var refused *daemonclient.APIError
	if !errors.As(err, &refused) || refused.Code != http.StatusText(refused.StatusCode) {
		return false
	}
	return refused.StatusCode == http.StatusNotFound || refused.StatusCode == http.StatusMethodNotAllowed
}

func (c cliDeps) pluginNew(ctx context.Context, args []string) int {
	var options scaffold.Options
	folder, code := c.pluginFlags("new", "<folder> --template "+strings.Join(scaffold.Templates(), "|"), args, 1, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&options.Template, "template", "", "what to start from: "+strings.Join(scaffold.Templates(), ", ")+" (required)")
		fs.StringVar(&options.ID, "id", "", "plugin id, like acme.database (default: from the folder)")
		fs.StringVar(&options.Name, "name", "", "plugin name (default: from the folder)")
	})
	if code >= 0 {
		return code
	}
	if options.Template == "" {
		fmt.Fprintf(c.stderr, "--template is required: %s\n", strings.Join(scaffold.Templates(), ", "))
		return 2
	}
	item, err := scaffold.Create(ctx, folder[0], options)
	if err != nil {
		return c.pluginFailed(err)
	}
	fmt.Fprintf(c.stdout, "Created %s (%s) in %s\n\nNext:\n  conduit plugin check %s\n  conduit plugin dev %s\n  conduit plugin docs\n",
		item.Manifest.Name, item.Manifest.ID, item.BaseDir, folder[0], folder[0])
	return 0
}

func (c cliDeps) pluginCheck(ctx context.Context, args []string) int {
	var asJSON bool
	folder, code := c.pluginFlags("check", "[folder]", args, 0, 1, func(fs *flag.FlagSet) {
		fs.BoolVar(&asJSON, "json", false, "print JSON")
	})
	if code >= 0 {
		return code
	}
	dir := "."
	if len(folder) == 1 {
		dir = folder[0]
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return c.pluginFailed(err)
	}
	item, warnings, problems := panelbundle.CheckFolder(ctx, dir)
	if asJSON {
		out := map[string]any{"valid": len(problems) == 0, "problems": problems, "warnings": warnings}
		if item.Manifest.ID != "" {
			out["manifest"], out["access"] = item.Manifest, rules.DescribeAccess(item.Manifest)
		}
		if code := c.writeJSONOut(out); code != 0 {
			return code
		}
	} else {
		for _, warning := range warnings {
			fmt.Fprintf(c.stdout, "Warning: %s\n", warning)
		}
		printProblems(c.stdout, problems)
		if item.Manifest.ID != "" {
			printPlugin(c.stdout, item.Manifest, rules.DescribeAccess(item.Manifest))
		}
		if len(problems) == 0 {
			fmt.Fprintln(c.stdout, "\nNo mistakes found. The code of the plugin was not run.")
		}
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

func (c cliDeps) pluginDev(ctx context.Context, args []string) int {
	var once bool
	folder, code := c.pluginFlags("dev", "<folder>", args, 1, 1, func(fs *flag.FlagSet) {
		fs.BoolVar(&once, "once", false, "link the folder and end, without showing the logs")
	})
	if code >= 0 {
		return code
	}
	dir, err := filepath.Abs(folder[0])
	if err != nil {
		return c.pluginFailed(err)
	}
	return c.withPluginDaemon(ctx, func(client *daemonclient.Client) error {
		snap, err := client.LinkPlugin(ctx, dir)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "%s (%s) now runs from %s and reloads when you save a file.\nTo stop that: conduit plugin remove %s. Your folder stays.\n", snap.Name, snap.ID, dir, snap.ID)
		if snap.Approval.Kind == plugins.ApprovalRequired {
			fmt.Fprintln(c.stdout, approveInApp)
		}
		if once {
			return c.printLogs(ctx, client, snap.ID)
		}
		fmt.Fprintln(c.stdout, "Showing its logs. Press Ctrl+C to end; the plugin stays linked.")
		return c.followLogs(ctx, client, snap.ID)
	})
}

func (c cliDeps) pluginDocs(_ context.Context, args []string) int {
	topic, code := c.pluginFlags("docs", "["+strings.Join(plugindocs.Topics(), "|")+"]", args, 0, 1, nil)
	if code >= 0 {
		return code
	}
	if len(topic) == 0 {
		topic = []string{plugindocs.Start}
	}
	text, err := plugindocs.Topic(topic[0], buildinfo.Version())
	if err != nil {
		return c.pluginFailed(err)
	}
	fmt.Fprint(c.stdout, text)
	return 0
}

func (c cliDeps) pluginList(ctx context.Context, args []string) int {
	var asJSON, all bool
	_, code := c.pluginFlags("list", "", args, 0, 0, func(fs *flag.FlagSet) {
		fs.BoolVar(&asJSON, "json", false, "print JSON")
		fs.BoolVar(&all, "all", false, "also the plugins that are part of Conduit")
	})
	if code >= 0 {
		return code
	}
	return c.withPluginDaemon(ctx, func(client *daemonclient.Client) error {
		found, warnings, err := client.ListPlugins(ctx)
		if err != nil {
			return err
		}
		if !all {
			found = slices.DeleteFunc(found, func(p plugins.RuntimeSnapshot) bool { return p.Builtin })
		}
		if asJSON {
			c.writeJSONOut(map[string]any{"plugins": found, "warnings": warnings})
			return nil
		}
		for _, plugin := range found {
			state := string(plugin.State)
			if plugin.Approval.Kind == plugins.ApprovalRequired {
				state = "needs approval"
			}
			if plugin.WaitingUpdate != nil {
				state += ", version " + plugin.WaitingUpdate.Manifest.Version + " waits for approval"
			}
			fmt.Fprintf(c.stdout, "%s  %s  %s  %s\n", plugin.ID, plugin.Version, state, describeOrigin(plugin.Approval.Origin, plugin.Builtin))
		}
		if len(found) == 0 {
			fmt.Fprintln(c.stdout, "No plugins are installed.")
		}
		for _, warning := range warnings {
			fmt.Fprintf(c.stderr, "Warning: %s\n", warning)
		}
		return nil
	})
}

func (c cliDeps) pluginInstall(ctx context.Context, args []string) int {
	var version string
	var yes bool
	address, code := c.pluginFlags("install", "<https or ssh address of a Git repository>", args, 1, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&version, "version", "", "tag, branch or full commit id (default: the newest version tag)")
		fs.BoolVar(&yes, "yes", false, "do not ask")
	})
	if code >= 0 {
		return code
	}
	if !yes && !c.isInteractive() {
		fmt.Fprintln(c.stderr, "install needs --yes when nobody can answer a question")
		return 2
	}
	return c.withPluginDaemon(ctx, func(client *daemonclient.Client) error {
		staged, err := client.PreviewPlugin(ctx, address[0], version)
		if err != nil {
			return err
		}
		printPlugin(c.stdout, staged.Preview.Manifest, staged.Preview.Access)
		fmt.Fprintf(c.stdout, "From:       %s\n", describeOrigin(staged.Preview.Approval.Origin, false))
		if warning := approvalWarnings[originReason(staged.Preview.Approval.Origin)]; warning != "" {
			fmt.Fprintf(c.stdout, "Warning: %s\n", warning)
		}
		if !yes && !c.confirm("Install it?") {
			return errors.Join(errors.New("not installed"), client.CancelPluginInstall(ctx, staged.InstallID))
		}
		snap, err := client.InstallPlugin(ctx, staged)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "Installed %s %s.\n", snap.Name, snap.Version)
		if snap.Approval.Kind == plugins.ApprovalRequired {
			fmt.Fprintln(c.stdout, "It does not run yet. "+approveInApp)
		}
		return nil
	})
}

func (c cliDeps) pluginUpdate(ctx context.Context, args []string) int {
	var version string
	var checkOnly bool
	ids, code := c.pluginFlags("update", "[id]", args, 0, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&version, "version", "", "tag, branch or full commit id (needs an id)")
		fs.BoolVar(&checkOnly, "check", false, "only show what is new")
	})
	if code >= 0 {
		return code
	}
	if version != "" && len(ids) == 0 {
		fmt.Fprintln(c.stderr, "--version needs the id of a plugin")
		return 2
	}
	return c.withPluginDaemon(ctx, func(client *daemonclient.Client) error {
		if version != "" && !checkOnly {
			return c.updateOne(ctx, client, ids[0], version)
		}
		checks, err := client.CheckPluginUpdates(ctx)
		if err != nil {
			return err
		}
		if len(ids) == 1 {
			checks = slices.DeleteFunc(checks, func(check plugins.UpdateCheck) bool { return check.PluginID != ids[0] })
			if len(checks) == 0 {
				return fmt.Errorf("%s is not installed from Git", ids[0])
			}
		}
		if len(checks) == 0 {
			fmt.Fprintln(c.stdout, "No plugins are installed from Git.")
		}
		var failed []error
		for _, check := range checks {
			switch {
			case check.State == plugins.UpdateFailed:
				failed = append(failed, fmt.Errorf("%s: %s (%s)", check.PluginID, check.Detail, check.Code))
			case check.State == plugins.UpdateAvailable && !checkOnly:
				if err := c.updateOne(ctx, client, check.PluginID, ""); err != nil {
					failed = append(failed, fmt.Errorf("%s: %w", check.PluginID, err))
				}
			case check.State == plugins.UpdateAvailable:
				fmt.Fprintf(c.stdout, "%s: %s -> %s\n", check.PluginID, describeRelease(check.Current), describeRelease(*check.Latest))
				if check.TagMoved {
					fmt.Fprintf(c.stdout, "Warning: %s\n", approvalWarnings[plugins.ReasonTagMoved])
				}
			case check.State == plugins.UpdateWaiting:
				fmt.Fprintf(c.stdout, "%s: %s waits for approval. %s\n", check.PluginID, describeRelease(*check.Latest), approveInApp)
			default:
				fmt.Fprintf(c.stdout, "%s: up to date, %s\n", check.PluginID, describeRelease(check.Current))
			}
		}
		return errors.Join(failed...)
	})
}

func (c cliDeps) updateOne(ctx context.Context, client *daemonclient.Client, pluginID, version string) error {
	result, err := client.UpdatePlugin(ctx, pluginID, version)
	if err != nil {
		return err
	}
	switch result.State {
	case plugins.UpdateWaiting:
		waiting := result.Plugin.WaitingUpdate
		fmt.Fprintf(c.stdout, "%s: version %s needs an approval, so version %s stays for now. %s\n", pluginID, waiting.Manifest.Version, result.Plugin.Version, approveInApp)
		if warning := approvalWarnings[waiting.Approval.Reason]; warning != "" {
			fmt.Fprintf(c.stdout, "Warning: %s\n", warning)
		}
	case plugins.UpdateInstalled:
		fmt.Fprintf(c.stdout, "%s: updated to version %s\n", pluginID, result.Plugin.Version)
	default:
		fmt.Fprintf(c.stdout, "%s: up to date\n", pluginID)
	}
	return nil
}

func (c cliDeps) pluginRemove(ctx context.Context, args []string) int {
	var deleteData, yes bool
	ids, code := c.pluginFlags("remove", "<id>", args, 1, 1, func(fs *flag.FlagSet) {
		fs.BoolVar(&deleteData, "delete-data", false, "also delete the data that the plugin saved")
		fs.BoolVar(&yes, "yes", false, "do not ask")
	})
	if code >= 0 {
		return code
	}
	if !yes {
		if !c.isInteractive() {
			fmt.Fprintln(c.stderr, "remove needs --yes when nobody can answer a question")
			return 2
		}
		if !c.confirm(fmt.Sprintf("Remove %s?", ids[0])) {
			return 1
		}
	}
	return c.withPluginDaemon(ctx, func(client *daemonclient.Client) error {
		if err := client.RemovePlugin(ctx, ids[0], deleteData); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "Removed %s.\n", ids[0])
		return nil
	})
}

func (c cliDeps) pluginLogs(ctx context.Context, args []string) int {
	var follow bool
	ids, code := c.pluginFlags("logs", "<id>", args, 1, 1, func(fs *flag.FlagSet) {
		fs.BoolVar(&follow, "follow", false, "keep showing new lines until Ctrl+C")
	})
	if code >= 0 {
		return code
	}
	return c.withPluginDaemon(ctx, func(client *daemonclient.Client) error {
		if follow {
			return c.followLogs(ctx, client, ids[0])
		}
		return c.printLogs(ctx, client, ids[0])
	})
}

func (c cliDeps) printLogs(ctx context.Context, client *daemonclient.Client, pluginID string) error {
	logs, err := client.PluginLogs(ctx, pluginID)
	if err != nil {
		return err
	}
	printStatus(c.stdout, logs)
	for _, line := range logs.Output {
		fmt.Fprintln(c.stdout, line)
	}
	return nil
}

func (c cliDeps) followLogs(ctx context.Context, client *daemonclient.Client, pluginID string) error {
	var status string
	var output []string
	ticker := time.NewTicker(pluginLogInterval)
	defer ticker.Stop()
	for {
		logs, err := client.PluginLogs(ctx, pluginID)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		var text strings.Builder
		printStatus(&text, logs)
		if text.String() != status {
			status = text.String()
			fmt.Fprint(c.stdout, status)
		}
		for _, line := range newLines(output, logs.Output) {
			fmt.Fprintln(c.stdout, line)
		}
		output = logs.Output
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// newLines returns the end of now that before does not have. Both are the last
// lines of one stream, so the longest overlap shows where the new ones start.
func newLines(before, now []string) []string {
	for skip := range before {
		if rest := before[skip:]; len(rest) <= len(now) && slices.Equal(rest, now[:len(rest)]) {
			return now[len(rest):]
		}
	}
	return now
}

func printStatus(out io.Writer, logs plugins.PluginLogs) {
	state := string(logs.State)
	switch {
	case logs.Approval == plugins.ApprovalRequired:
		state = "needs approval"
	case state == "":
		state = "cannot be loaded"
	}
	fmt.Fprintf(out, "[%s] %s\n", logs.PluginID, state)
	if logs.LastError != "" {
		fmt.Fprintf(out, "Last error: %s\n", logs.LastError)
	}
	if logs.Development != nil {
		printProblems(out, logs.Development.Problems)
	}
}

func printProblems(out io.Writer, problems []plugins.BuildProblem) {
	for _, problem := range problems {
		place := problem.File
		if problem.Line > 0 {
			place += fmt.Sprintf(":%d", problem.Line)
			if problem.Column > 0 {
				place += fmt.Sprintf(":%d", problem.Column)
			}
		}
		fmt.Fprintf(out, "%s: %s\n", place, problem.Message)
	}
}

func (c cliDeps) isInteractive() bool { return c.interactive != nil && c.interactive() }

func (c cliDeps) confirm(question string) bool {
	fmt.Fprintf(c.stdout, "%s [y/N] ", question)
	answer, _ := bufio.NewReader(c.stdin).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	nothing, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, nothing)
}

func describeRelease(release plugins.Release) string {
	short := release.Commit[:min(len(release.Commit), 12)]
	switch {
	case release.Tag != "":
		return release.Tag + " (" + short + ")"
	case release.Branch != "":
		return release.Branch + " (" + short + ")"
	}
	return short
}

func describeOrigin(origin plugins.Origin, builtin bool) string {
	switch {
	case builtin:
		return "part of Conduit"
	case origin.Kind == plugins.OriginGit:
		return origin.Repository + " at " + describeRelease(plugins.Release{Commit: origin.Commit, Tag: origin.Tag, Branch: origin.Branch})
	case origin.Kind == plugins.OriginDev:
		return "development folder " + origin.Path
	}
	return "folder on this computer"
}

var approvalWarnings = map[plugins.ApprovalReason]string{
	plugins.ReasonUnnamedCommit: "no tag or branch of the repository points to this commit, so it may be from someone else.",
	plugins.ReasonTagMoved:      "the tag points to another commit than before. The author or someone else moved it.",
	plugins.ReasonWriteNowReads: "something that agents had to ask for now says that it only reads, so they would use it without asking.",
}

// originReason finds the unnamed commit also in a first install, where the
// reason for the approval is another one.
func originReason(origin plugins.Origin) plugins.ApprovalReason {
	if rules.IsUnnamedCommit(origin) {
		return plugins.ReasonUnnamedCommit
	}
	return ""
}

var levelWords = map[plugins.ExecutionLevel]string{
	plugins.LevelData:           "content only; Conduit does not ask before it is used",
	plugins.LevelDeclarative:    "starts programs that are already installed on the computer",
	plugins.LevelSandboxedUI:    "isolated panels, without access to the computer except what is listed here",
	plugins.LevelTrustedProcess: "runs its own process with all rights of the user; this is not a sandbox",
}

var permissionWords = map[plugins.Permission]string{
	plugins.PermissionFilesRead:           "read the files of the open project",
	plugins.PermissionClipboardWrite:      "copy text to the clipboard",
	plugins.PermissionChatCompose:         "write in the message box, without sending",
	plugins.PermissionNotificationsCreate: "show notifications",
	plugins.PermissionThreadsRead:         "see the names of projects, threads and agents, and what waits for approval",
	plugins.PermissionMessagesRead:        "read what the user and the agents write",
	plugins.PermissionMessagesSend:        "write in chats",
	plugins.PermissionCardsRead:           "read the cards on the board",
	plugins.PermissionCardsWrite:          "create and move cards on the board",
	plugins.PermissionAgentsRun:           "start agents by itself, which uses the subscription or credits of the user",
}

// printPlugin says in plain words what a plugin is and what it wants.
func printPlugin(out io.Writer, manifest plugins.Manifest, access plugins.AccessSummary) {
	line := func(label, value string) { fmt.Fprintf(out, "%-11s %s\n", label+":", value) }
	line("Plugin", fmt.Sprintf("%s %s (%s)", manifest.Name, manifest.Version, manifest.ID))
	if manifest.Description != "" {
		line("About", manifest.Description)
	}
	line("Level", fmt.Sprintf("%s: %s", access.Level, levelWords[access.Level]))
	for _, process := range access.Processes {
		line("Starts", process.CommandLine)
		if process.DownloadsCode {
			line("Downloads", "this program can download the code that it runs again at every start")
		}
	}
	for _, permission := range access.Permissions {
		line("May", cmp.Or(permissionWords[permission], string(permission)))
	}
	for _, event := range access.Events {
		line("Hears", string(event))
	}
	for _, credential := range access.Credentials {
		line("Reads", fmt.Sprintf("the saved credential %s, as %s", credential.Provider, credential.EnvVar))
	}
	for _, name := range access.Environment {
		line("Reads", "the environment variable "+name)
	}
	for _, tool := range access.Tools {
		line("Agent tool", fmt.Sprintf("%s (%ss)", tool.Name, tool.Access))
	}
	for _, method := range access.Methods {
		line("Method", fmt.Sprintf("%s (%ss)", method.Name, method.Access))
	}
	for _, panel := range access.Panels {
		line("Panel", panel.Title)
	}
	for _, renderer := range access.Renderers {
		line("Viewer", renderer.Title)
	}
	for _, language := range access.Languages {
		line("Language", language.Name)
	}
}
