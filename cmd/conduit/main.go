package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/MartinAndreev/conduit/internal/app/startup"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/shellenv"
	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
	"github.com/MartinAndreev/conduit/internal/startupinfra"
	"github.com/MartinAndreev/conduit/internal/tui"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "daemon" {
		os.Exit(runDaemonCommand(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "tui" {
		os.Exit(runTUICommand(os.Args[2:], os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-bridge" {
		os.Exit(runMCPBridgeCommand(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == updatesinfra.HelperCommand {
		os.Exit(runUpdateHelper(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == shellenv.Command {
		if err := shellenv.Print(os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "help" {
		os.Args[1] = "--help"
	}
	language := flag.String("lang", "en", "interface language: en or bg")
	startupMode := flag.Bool("startup", false, "run the startup diagnostics screen instead of connecting to the daemon TUI")
	version := flag.Bool("version", false, "print the version")
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintln(out, "Conduit — terminal application and headless CLI")
		fmt.Fprintln(out, "Usage: conduit [--help] [--version] [--lang en|bg] [--startup]")
		fmt.Fprintln(out, "       conduit tui [--home PATH] [--auto-start=true]")
		fmt.Fprintln(out, "       conduit daemon [--home PATH] [--listen ADDR]")
		fmt.Fprintln(out, "       conduit mcp-bridge --socket PATH --owner-pid PID [--token-env VAR]")
		fmt.Fprintln(out, "       conduit run [flags]")
		fmt.Fprintln(out, "       conduit bots <list|show|skills|groups|trust|memory> [flags]")
		fmt.Fprintln(out, "       conduit chat <group|dm|home|send|attach|messages|compact|slash|settings|pause|stop|resume> [flags]")
		fmt.Fprintln(out, "       conduit approvals <list|show|approve|dismiss> [flags]")
		fmt.Fprintln(out, "       conduit notifications <list|read|dismiss> [flags]")
		fmt.Fprintln(out, "       conduit assistant <summary|defer|deferred|cancel> [flags]")
		fmt.Fprintln(out, "       conduit threads <list|create|show|promote|archive> [flags]")
		fmt.Fprintln(out, "       conduit worktrees <list|create|merge-back|delete|reconcile> [flags]")
		fmt.Fprintln(out, "       conduit memory <preview|audit> [flags]")
		fmt.Fprintln(out, "       conduit plugin <new|check|dev|docs|list|install|update|remove|logs> [flags]")
		fmt.Fprintln(out, "Run without flags to open the terminal application.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *version {
		fmt.Println("conduit " + buildinfo.Version())
		return
	}
	if flag.NArg() != 0 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		os.Exit(defaultCLI().dispatch(ctx, flag.Args()))
	}
	if *startupMode {
		if err := tui.RunLocale(startup.Service{Repository: startupinfra.Files{}, Detector: startupinfra.Detector{}, Migrator: startupinfra.Files{}}, i18n.Normalize(*language)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(runTUICommand([]string{"--lang", *language}, os.Stderr))
}
