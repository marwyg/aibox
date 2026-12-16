package cli

import (
	"strings"
	"testing"

	"github.com/marwyg/aibox/internal/box"
	"github.com/marwyg/aibox/internal/podman"
	"github.com/marwyg/aibox/internal/wizard"
)

func TestTheActivityLogRecordsACommandFromStartToEnd(t *testing.T) {
	test := newTestApp(t)

	test.mustRun(t, "create", "webshop", "--yes")

	recorded := test.activity.String()
	for _, want := range []string{
		"2026-11-27 14:00:00.000 [4711] aibox create webshop --yes (version " + Version + ")",
		"host computer: user anna (1000), desktop GNOME, Wayland /run/user/1000/wayland-0, no X11, GPU /dev/dri/renderD128",
		"saved the settings of new box \"webshop\":",
		"    release = \"latest\"",
		"ran: podman build --tag localhost/aibox-webshop",
		"ran: podman create --cdi-spec-dir=",
		" --name=aibox-webshop ",
		"→ ok, 0.00 s",
		"] finished\n",
	} {
		assertContains(t, recorded, want)
	}
}

func TestTheActivityLogRecordsFailuresWithPodmansAnswer(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.podman.Respond([]string{"start"}, "", &podman.CommandError{ExitCode: 125, Message: "Error: pasta failed"})
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)

	err := test.run("start", "webshop")

	if err == nil {
		t.Fatal("expected the start to fail")
	}
	recorded := test.activity.String()
	// Podman's own words are on a line of their own, marked as not written by aibox.
	assertContains(t, recorded, "    → exit status 125, 0.00 s\n")
	assertContains(t, recorded, "    | Error: pasta failed\n")
	// The "failed" record points to it and does not repeat it without the mark.
	assertContains(t, recorded, "failed with exit status 125: (podman's message is in the record of that command, above)")
	if strings.Count(recorded, "Error: pasta failed") != 1 {
		t.Errorf("podman's message is in the log more than once:\n%s", recorded)
	}
	assertContains(t, recorded, "] failed: ")
}

func TestTheActivityLogNeverHoldsTheKeyOfTheXServer(t *testing.T) {
	test := newX11TestApp(t)
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "running", 20000, 3), nil)

	test.mustRun(t, "enter", "webshop")

	recorded := test.activity.String()
	assertContains(t, recorded, "bytes given on its input (not recorded)")
	assertContains(t, recorded, "X11 :0 (key file found)")
	if strings.Contains(recorded, "secret") || strings.Contains(recorded, "mutter-Xwaylandauth") {
		t.Errorf("the key or the name of its file is in the log:\n%s", recorded)
	}
}

func TestTheActivityLogRecordsWhatAnEditChanged(t *testing.T) {
	test := newTestApp(t)
	test.saveOpenDefaults(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) {
		changed := options.Draft
		changed.GPU = false
		changed.Packages = append(slicesWithout(changed.Packages, "git"), "cowsay")
		return changed, true, nil
	}
	test.activity.Reset()

	test.mustRun(t, "edit", "webshop")

	recorded := test.activity.String()
	assertContains(t, recorded, "menu opened to change a box")
	assertContains(t, recorded, "menu confirmed")
	assertContains(t, recorded, "saved changed settings of box \"webshop\":")
	assertContains(t, recorded, "    packages: added [cowsay], removed [git]")
	assertContains(t, recorded, "    gpu: true → false")
	if strings.Contains(recorded, "release:") {
		t.Errorf("a setting that did not change was recorded:\n%s", recorded)
	}
}

func TestTheActivityLogRecordsACancelledMenu(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.RunWizard = func(options wizard.Options) (box.Box, bool, error) { return options.Draft, false, nil }

	test.mustRun(t, "edit", "webshop")

	assertContains(t, test.activity.String(), "menu cancelled")
}

func TestTheActivityLogRecordsQuestionsAndAnswers(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	test.Input = strings.NewReader("n\n")

	test.mustRun(t, "delete", "webshop")

	recorded := test.activity.String()
	assertContains(t, recorded, "asked: Delete box \"webshop\"?")
	assertContains(t, recorded, "answer: \"n\", taken as no")
}

func TestVerboseShowsEveryPodmanCommandBeforeItRuns(t *testing.T) {
	test := newTestApp(t)
	test.mustRun(t, "create", "webshop", "--yes")
	if test.errorOutput.Len() != 0 {
		t.Errorf("without --verbose nothing should be shown, got:\n%s", test.errorOutput)
	}
	test.podman.Respond([]string{"ps"}, containerList("aibox-webshop", "exited", 20000, 3), nil)

	test.mustRun(t, "start", "webshop", "--verbose")

	shown := test.errorOutput.String()
	assertContains(t, shown, "+ podman start --cdi-spec-dir="+test.Store.DeviceDescriptionDirectory()+" aibox-webshop\n")
	if strings.Contains(test.output.String(), "+ podman") {
		t.Error("--verbose must write to the error output, not mix with the normal output")
	}
}

func slicesWithout(list []string, unwanted string) []string {
	var kept []string
	for _, entry := range list {
		if entry != unwanted {
			kept = append(kept, entry)
		}
	}
	return kept
}
