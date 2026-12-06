package signal

// pollstore_test.go reaches into the package rather than through
// Connector's exported API, since putPoll, setVotes and their tables
// have no public surface. It uses a real SQLite database in a
// temporary directory, as privacy.md requires.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestPollStore_VoteAndCloseSurviveAReopen checks the same poll
// lifecycle poll_test.go checks against the connector, but against
// the store directly and across a close and reopen, standing in for
// a helper restart.
func TestPollStore_VoteAndCloseSurviveAReopen(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "signal")
	store, err := openMediaStore(t.Context(), dir, "acc1")
	if err != nil {
		t.Fatal(err)
	}

	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "Pizza?", options: []string{"Yes", "No"}, multipleChoice: false}); err != nil {
		t.Fatal(err)
	}
	if err := store.setVotes(t.Context(), "conv-1", "msg-1", "self", []int{0}); err != nil {
		t.Fatal(err)
	}
	if err := store.setVotes(t.Context(), "conv-1", "msg-1", "other", []int{0}); err != nil {
		t.Fatal(err)
	}
	if err := store.close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := openMediaStore(t.Context(), dir, "acc1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.close() }()

	poll, found, err := reopened.pollTally(t.Context(), "conv-1", "msg-1", "self")
	if err != nil {
		t.Fatal(err)
	}
	if !found || poll.Options[0].Votes != 2 || !poll.Options[0].Chosen || poll.TotalVoters != 2 {
		t.Fatalf("pollTally() = %+v found=%t", poll, found)
	}

	if err := reopened.closePoll(t.Context(), "conv-1", "msg-1"); err != nil {
		t.Fatal(err)
	}
	poll, found, err = reopened.pollTally(t.Context(), "conv-1", "msg-1", "self")
	if err != nil {
		t.Fatal(err)
	}
	if !found || !poll.Closed {
		t.Errorf("pollTally() after close = %+v found=%t, want closed", poll, found)
	}
}

// TestPollStore_ReSendNeverRelabelsAnAlreadyTrackedPoll checks that a
// second putPoll call for the same message id, such as the author
// resending its creation, leaves the question and option text it
// already saved unchanged: option ids are positions, so relabelling
// them after people have voted would move those votes to the new
// labels.
func TestPollStore_ReSendNeverRelabelsAnAlreadyTrackedPoll(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)
	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "Pizza?", options: []string{"Yes", "No"}, multipleChoice: false}); err != nil {
		t.Fatal(err)
	}

	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "Pizza??", options: []string{"No", "Yes"}, multipleChoice: true}); err != nil {
		t.Fatal(err)
	}

	poll, found, err := store.pollTally(t.Context(), "conv-1", "msg-1", "")
	if err != nil || !found {
		t.Fatalf("pollTally() = found %t, %v", found, err)
	}
	if poll.Question != "Pizza?" || poll.MultipleChoice {
		t.Errorf("poll = %+v, want the first report kept", poll)
	}
	if poll.Options[0].Text != "Yes" || poll.Options[1].Text != "No" {
		t.Errorf("Options = %+v, want the first labels kept", poll.Options)
	}
}

// TestPollStore_RevoteReplaces checks that a second vote from the
// same voter replaces their first, since Signal always sends a
// voter's whole current choice rather than a delta.
func TestPollStore_RevoteReplaces(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)

	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "Pizza?", options: []string{"Yes", "No"}, multipleChoice: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.setVotes(t.Context(), "conv-1", "msg-1", "voter", []int{0}); err != nil {
		t.Fatal(err)
	}
	if err := store.setVotes(t.Context(), "conv-1", "msg-1", "voter", []int{1}); err != nil {
		t.Fatal(err)
	}

	poll, found, err := store.pollTally(t.Context(), "conv-1", "msg-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if !found || poll.Options[0].Votes != 0 || poll.Options[1].Votes != 1 {
		t.Errorf("pollTally() after revote = %+v", poll.Options)
	}
}

// TestPutPoll_TrimsAnOversizedOptionList checks that a poll naming
// more options than domain.MaxPollOptions is stored with only the
// first MaxPollOptions kept, rather than growing poll_options without
// bound.
func TestPutPoll_TrimsAnOversizedOptionList(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)

	options := make([]string, domain.MaxPollOptions+50)
	for i := range options {
		options[i] = "option"
	}
	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "q", options: options, multipleChoice: false}); err != nil {
		t.Fatal(err)
	}

	got, err := store.pollOptions(t.Context(), "conv-1", "msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != domain.MaxPollOptions {
		t.Errorf("pollOptions() kept %d options, want %d", len(got), domain.MaxPollOptions)
	}
}

// TestPutPoll_CapsOptionTextLength checks that an oversized option's
// text is capped to domain.MaxPollOptionTextLength rather than stored
// in full.
func TestPutPoll_CapsOptionTextLength(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)

	huge := strings.Repeat("a", domain.MaxPollOptionTextLength+500)
	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "q", options: []string{huge}, multipleChoice: false}); err != nil {
		t.Fatal(err)
	}

	got, err := store.pollOptions(t.Context(), "conv-1", "msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("pollOptions() = %+v, want one option", got)
	}
	if n := domain.UTF16Len(got[0].Text); n > domain.MaxPollOptionTextLength {
		t.Errorf("option text is %d UTF-16 units, want at most %d", n, domain.MaxPollOptionTextLength)
	}
}

// TestSetVotes_DropsAVoteForAnUntrackedPoll checks that a vote naming
// a message id this store never saw a poll created under stores
// nothing, rather than letting a made-up poll grow poll_votes.
func TestSetVotes_DropsAVoteForAnUntrackedPoll(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)

	if err := store.setVotes(t.Context(), "conv-1", "made-up-msg", "voter", []int{0, 1, 2}); err != nil {
		t.Fatal(err)
	}

	_, total, err := store.pollVoters(t.Context(), "conv-1", "made-up-msg")
	if err != nil {
		t.Fatal(err)
	}
	if total != 0 {
		t.Errorf("pollVoters() reported %d voters for an untracked poll, want 0", total)
	}
}

// TestSetVotes_CapsIndexesAtTheTrackedPollsOwnOptionCount checks that
// a vote naming tens of thousands of indexes stores at most one row
// per the poll's own real option, never one per index named.
func TestSetVotes_CapsIndexesAtTheTrackedPollsOwnOptionCount(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)

	options := make([]string, domain.MaxPollOptions)
	for i := range options {
		options[i] = "option"
	}
	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "q", options: options, multipleChoice: true}); err != nil {
		t.Fatal(err)
	}

	indexes := make([]int, 50000)
	for i := range indexes {
		indexes[i] = i
	}
	if err := store.setVotes(t.Context(), "conv-1", "msg-1", "voter", indexes); err != nil {
		t.Fatal(err)
	}

	votersByOption, total, err := store.pollVoters(t.Context(), "conv-1", "msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Errorf("pollVoters() reported %d voters, want 1", total)
	}
	if len(votersByOption) != domain.MaxPollOptions {
		t.Errorf("voted for %d options, want at most %d", len(votersByOption), domain.MaxPollOptions)
	}
}

// TestOpenMediaStore_CleansUpOrphanPollRows checks that reopening a
// store removes votes for a poll never tracked and options or votes
// an earlier, uncapped build left past domain.MaxPollOptions, so an
// account upgrading from that build does not keep carrying them.
func TestOpenMediaStore_CleansUpOrphanPollRows(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "signal")
	store, err := openMediaStore(t.Context(), dir, "acc1")
	if err != nil {
		t.Fatal(err)
	}

	// A vote for a poll this account never tracked, as an earlier
	// uncapped setVotes would have stored it.
	const rawVote = `INSERT INTO poll_votes (conversation_id, message_id, voter_id, option_id) VALUES (?, ?, ?, ?)`
	if _, err := store.db.ExecContext(t.Context(), rawVote, "conv-1", "orphan-msg", "voter", formatOptionID(0)); err != nil {
		t.Fatal(err)
	}

	// A tracked poll with one option saved past the cap, and a vote
	// for it, as an earlier uncapped putPoll and setVotes would have
	// stored them.
	if err := store.putPoll(t.Context(), "conv-1", "msg-1", newPoll{question: "q", options: []string{"a", "b"}, multipleChoice: false}); err != nil {
		t.Fatal(err)
	}
	beyondCapID := formatOptionID(domain.MaxPollOptions)
	const rawOption = `INSERT INTO poll_options (conversation_id, message_id, option_id, text, position) VALUES (?, ?, ?, ?, ?)`
	if _, err := store.db.ExecContext(t.Context(), rawOption, "conv-1", "msg-1", beyondCapID, "extra", domain.MaxPollOptions); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(t.Context(), rawVote, "conv-1", "msg-1", "voter2", beyondCapID); err != nil {
		t.Fatal(err)
	}

	if err := store.close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := openMediaStore(t.Context(), dir, "acc1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.close() }()

	if _, total, err := reopened.pollVoters(t.Context(), "conv-1", "orphan-msg"); err != nil || total != 0 {
		t.Errorf("pollVoters() for the untracked poll = %d voters, err=%v, want 0", total, err)
	}

	options, err := reopened.pollOptions(t.Context(), "conv-1", "msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(options) != 2 {
		t.Errorf("pollOptions() = %+v, want the two tracked options with the orphan trimmed", options)
	}

	if _, total, err := reopened.pollVoters(t.Context(), "conv-1", "msg-1"); err != nil || total != 0 {
		t.Errorf("pollVoters() = %d voters, err=%v, want the orphan vote removed", total, err)
	}
}

func TestPollStore_UnknownMessageNotFound(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)

	_, found, err := store.pollTally(t.Context(), "conv-1", "missing", "")
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Error("pollTally() found a poll never saved")
	}
}

// TestNextVoteCount_IncrementsPerVoterPerMessage checks that each
// voter's own counter for a poll starts at one and increases with
// every vote, independently of any other voter's or message's own
// counter.
func TestNextVoteCount_IncrementsPerVoterPerMessage(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)

	first, err := store.nextVoteCount(t.Context(), "conv-1", "msg-1", "voter-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.nextVoteCount(t.Context(), "conv-1", "msg-1", "voter-1")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.nextVoteCount(t.Context(), "conv-1", "msg-1", "voter-2")
	if err != nil {
		t.Fatal(err)
	}

	if first != 1 || second != 2 {
		t.Errorf("nextVoteCount() = %d, %d, want 1, 2", first, second)
	}
	if other != 1 {
		t.Errorf("a second voter's nextVoteCount() = %d, want 1", other)
	}
}

// TestPollStore_ClosedDatabaseErrors checks that every poll write and
// read reports an error, rather than silently losing or fabricating
// data, once the underlying database is closed.
func TestPollStore_ClosedDatabaseErrors(t *testing.T) {
	t.Parallel()

	store := newTestMediaStore(t)
	if err := store.close(); err != nil {
		t.Fatal(err)
	}

	if err := store.putPoll(t.Context(), "c", "m", newPoll{question: "q", options: []string{"a"}, multipleChoice: false}); err == nil {
		t.Error("putPoll() on a closed store succeeded")
	}
	if err := store.setVotes(t.Context(), "c", "m", "v", []int{0}); err == nil {
		t.Error("setVotes() on a closed store succeeded")
	}
	if err := store.closePoll(t.Context(), "c", "m"); err == nil {
		t.Error("closePoll() on a closed store succeeded")
	}
	if _, _, err := store.pollTally(t.Context(), "c", "m", "v"); err == nil {
		t.Error("pollTally() on a closed store succeeded")
	}
	if _, err := store.pollOptions(t.Context(), "c", "m"); err == nil {
		t.Error("pollOptions() on a closed store succeeded")
	}
	if _, _, err := store.pollVoters(t.Context(), "c", "m"); err == nil {
		t.Error("pollVoters() on a closed store succeeded")
	}
}
