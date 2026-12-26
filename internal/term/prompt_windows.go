package term

// AtPrompt is not known on Windows.
func (t *Term) AtPrompt() bool { return false }
