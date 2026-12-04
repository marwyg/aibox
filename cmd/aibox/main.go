// Command aibox creates isolated development containers for AI coding agents.
package main

import (
	"fmt"
	"os"
	"os/signal"

	"aibox/internal/activitylog"
	"aibox/internal/agents"
	"aibox/internal/box"
	"aibox/internal/cli"
	"aibox/internal/host"
	"aibox/internal/picker"
	"aibox/internal/podman"
	"aibox/internal/ports"
	"aibox/internal/wizard"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, cli.FormatError("aibox: "+err.Error(), os.Stderr))
		os.Exit(1)
	}
}

// run connects the commands to the real computer: the real host, the real files
// and the real podman.
func run() error {
	hostFacts, err := host.Detect()
	if err != nil {
		return err
	}

	app := &cli.App{
		Store:       box.StoreFor(hostFacts.HomeDirectory, os.Getenv),
		Host:        hostFacts,
		Output:      os.Stdout,
		ErrorOutput: os.Stderr,
		Input:       os.Stdin,
		RunWizard:   wizard.Run,
		PickBox:     picker.Run,
		CanBind:     ports.CanBind,

		WatchInterrupt: watchInterrupt,
	}
	app.Podman = podman.NewClient(app.WatchPodman(podman.NewRealRunner(os.Getenv)))

	// Without its log aibox still works; the user is told, because they may rely on it.
	activity, logFile, err := activitylog.Open(app.Store.ActivityLogPath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "aibox: note: nothing is recorded in the activity log: %v\n", err)
	} else {
		defer logFile.Close()
		app.Activity = activity
	}

	// A mistake in the user's agents file must not lock the user out of aibox:
	// the built-in agents are used, and the user is told what to correct. This
	// comes after opening the log, so that the note is recorded as well.
	app.Agents, err = agents.Load(app.Store.AgentsPath())
	if err != nil && !cli.IsCompletion(os.Args[1:]) {
		message := fmt.Sprintf("note: your changes to the AI agents are not used: %v", err)
		app.Activity.Record("%s", message)
		fmt.Fprintln(os.Stderr, cli.FormatError("aibox: "+message, os.Stderr))
	}
	return app.Execute(os.Args[1:])
}

// watchInterrupt catches ctrl+c until stop is called (see cli.App.WatchInterrupt).
func watchInterrupt() (interrupted func() bool, stop func()) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)

	wasInterrupted := false
	interrupted = func() bool {
		select {
		case <-signals:
			wasInterrupted = true
		default:
		}
		return wasInterrupted
	}
	return interrupted, func() { signal.Stop(signals) }
}
