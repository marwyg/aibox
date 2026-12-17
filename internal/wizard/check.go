package wizard

import (
	"slices"

	"github.com/marwyg/aibox/internal/box"
)

// problemsOf lists what is wrong with a draft, one problem per entry. The list is
// empty when the draft can be confirmed. The rules themselves live in package box;
// this adds the checks against the other boxes: a name that is taken, and a
// shared folder that overlaps with that of another box.
func problemsOf(options Options, draft box.Box) []string {
	var agentProblems []string
	_, unknown := options.Agents.Chosen(draft.Agents)
	for _, id := range unknown {
		agentProblems = append(agentProblems, options.Agents.UnknownError(id, `untick it under "AI agents"`).Error())
	}
	if options.Mode == ModeSetup {
		return append(box.DefaultsProblems(draft, options.Host), agentProblems...)
	}

	resolvedBox := box.Resolve(draft, options.Host)
	problems := append(box.Problems(resolvedBox, options.Host), agentProblems...)
	if options.Mode == ModeCreate && slices.Contains(options.ExistingNames, draft.Name) {
		problems = append(problems, box.NameTakenError(draft.Name).Error())
	}
	// A folder that cannot be used anyway (the home directory, say) overlaps with
	// every box; one message about it is enough.
	if box.ValidateSharedFolder(resolvedBox, options.Host) != nil {
		return problems
	}
	if err := box.SharedFolderConflict(resolvedBox, options.OtherBoxes); err != nil {
		problems = append(problems, err.Error())
	}
	return problems
}

// changeText stores text that the user typed for a setting (see changeDraft).
func changeText(changedSetting setting, draft box.Box, text string, options Options) (box.Box, []string) {
	return changeDraft(draft, options, func(draft *box.Box) error { return changedSetting.storeText(draft, text) })
}

// changeDraft changes the draft with store, which stores what the user typed. When
// that can be used, it returns the changed draft and no problems. Otherwise it
// returns the draft as it was and the problems that keep it from being used: store
// cannot read it, or the draft would get problems that it did not have before.
//
// Only new problems count. A draft is often incomplete while the user works on it
// (a new box has no name at first), and that must not stop them from changing
// another setting. Everything is checked again when the user confirms.
func changeDraft(draft box.Box, options Options, store func(draft *box.Box) error) (box.Box, []string) {
	changedDraft := draft
	if err := store(&changedDraft); err != nil {
		return draft, []string{err.Error()}
	}
	if changedDraft.PortCount == options.Draft.PortCount {
		// The number of ports is what it was when the menu opened, perhaps after
		// trying another number. The box then keeps the ports it had.
		changedDraft.FirstPort = options.Draft.FirstPort
	}

	problemsBefore := problemsOf(options, draft)
	var newProblems []string
	for _, problem := range problemsOf(options, changedDraft) {
		if !slices.Contains(problemsBefore, problem) {
			newProblems = append(newProblems, problem)
		}
	}
	if len(newProblems) > 0 {
		return draft, newProblems
	}
	return changedDraft, nil
}
