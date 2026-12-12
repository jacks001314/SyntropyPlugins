package lesson

// PlaybackSteps orders main teaching steps in their stored sequence and places
// each aside immediately after the step it extends. Orphaned asides remain
// reachable at the end so a lesson never silently loses content.
func (l Lesson) PlaybackSteps() []Step {
	main := make([]Step, 0, len(l.Steps))
	byAnchor := make(map[string][]Step)
	for _, step := range l.Steps {
		if step.Aside != nil && step.Aside.AnchorStepID != "" {
			byAnchor[step.Aside.AnchorStepID] = append(byAnchor[step.Aside.AnchorStepID], step)
			continue
		}
		main = append(main, step)
	}
	sequence := make([]Step, 0, len(l.Steps))
	used := make(map[string]struct{}, len(l.Steps))
	for _, step := range main {
		sequence = append(sequence, step)
		used[step.ID] = struct{}{}
		for _, aside := range byAnchor[step.ID] {
			sequence = append(sequence, aside)
			used[aside.ID] = struct{}{}
		}
	}
	for _, step := range l.Steps {
		if _, present := used[step.ID]; !present {
			sequence = append(sequence, step)
			used[step.ID] = struct{}{}
		}
	}
	return sequence
}
