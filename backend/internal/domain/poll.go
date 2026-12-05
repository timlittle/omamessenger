package domain

// Poll is a poll's question, options and tallies, carried by a
// message's Media when Media.Kind is MediaPoll. TotalVoters is the
// service's own count of people who voted, which can exceed the sum of
// Options' Votes when MultipleChoice lets one voter pick several.
type Poll struct {
	Question       string       `json:"question"`
	Options        []PollOption `json:"options"`
	MultipleChoice bool         `json:"multipleChoice,omitempty"`
	Quiz           bool         `json:"quiz,omitempty"`
	Closed         bool         `json:"closed,omitempty"`
	TotalVoters    int          `json:"totalVoters,omitempty"`
}

// PollOption is one choice in a poll, with its current tally. Chosen is
// true when the signed-in user picked it. Correct is set only for a
// quiz, and only once the signed-in user has voted or the poll closed:
// a service that revealed the right answer any earlier would spoil it,
// so a connector leaves every option's Correct false until then.
type PollOption struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Votes   int    `json:"votes"`
	Chosen  bool   `json:"chosen,omitempty"`
	Correct bool   `json:"correct,omitempty"`
}

// MergePoll folds an update into the poll already stored for a
// message. Once a poll exists, its question, option text, ids and
// order are locked to what was first stored: an update can never
// relabel or reorder them, since a sender who resends a poll's
// creation message with swapped option labels must not move votes
// already cast against the old ones. Only tallies, each option's
// Chosen and Correct, Closed and TotalVoters follow the update; an
// option id the stored poll does not have is ignored. existing is nil
// the first time a message gets a poll, in which case update is
// returned as given.
func MergePoll(existing *Poll, update Poll) Poll {
	if existing == nil {
		return update
	}

	merged := *existing
	merged.Closed = update.Closed
	merged.TotalVoters = update.TotalVoters

	byID := make(map[string]PollOption, len(update.Options))
	for _, o := range update.Options {
		byID[o.ID] = o
	}

	merged.Options = make([]PollOption, len(existing.Options))
	for i, o := range existing.Options {
		if u, ok := byID[o.ID]; ok {
			o.Votes, o.Chosen, o.Correct = u.Votes, u.Chosen, u.Correct
		}
		merged.Options[i] = o
	}

	return merged
}
