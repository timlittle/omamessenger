package app_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

func TestMembers_ListsAGroupsMembers(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	group := f.conversation(t, "group", "Group", domain.KindGroup)
	f.members.members = []domain.Member{{ID: "u1", Name: "Nadia"}}

	got, err := f.commands.Members(t.Context(), group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, f.members.members) {
		t.Errorf("Members = %+v, want %+v", got, f.members.members)
	}
	if !slices.Equal(f.members.asked, []string{group.ID}) {
		t.Errorf("asked = %v, want [%s]", f.members.asked, group.ID)
	}
}

func TestMembers_EmptyForADirectChat(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	chat := f.conversation(t, "chat", "Chat", domain.KindDirect)
	f.members.members = []domain.Member{{ID: "u1", Name: "Nadia"}}

	got, err := f.commands.Members(t.Context(), chat.ID)
	if err != nil || len(got) != 0 {
		t.Errorf("Members(direct) = %+v, %v, want an empty list", got, err)
	}
	if len(f.members.asked) != 0 {
		t.Errorf("asked = %v, want no connector call for a direct chat", f.members.asked)
	}
}

func TestMembers_UnknownConversation(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)

	if _, err := f.commands.Members(t.Context(), "missing"); err == nil {
		t.Error("Members(missing): want an error")
	}
}

// TestMembers_CapsAnOversizedMemberList reproduces a service that
// reports more members than domain.MaxGroupMembers for one
// conversation: Members must never pass more than the cap through to
// the mention picker.
func TestMembers_CapsAnOversizedMemberList(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	group := f.conversation(t, "group", "Group", domain.KindGroup)

	members := make([]domain.Member, domain.MaxGroupMembers+50)
	for i := range members {
		members[i] = domain.Member{ID: "u", Name: "x"}
	}
	f.members.members = members

	got, err := f.commands.Members(t.Context(), group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != domain.MaxGroupMembers {
		t.Errorf("Members returned %d, want exactly %d", len(got), domain.MaxGroupMembers)
	}
}

// TestMembers_CapsAnOversizedMemberName reproduces a service that
// reports a member whose own name has no limit of its own: Members
// must cap it the same way SanitizeIncoming caps a message's own
// SenderName, before it ever reaches the mention picker.
func TestMembers_CapsAnOversizedMemberName(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	group := f.conversation(t, "group", "Group", domain.KindGroup)
	f.members.members = []domain.Member{{ID: "u1", Name: strings.Repeat("n", domain.MaxDisplayNameLength+10)}}

	got, err := f.commands.Members(t.Context(), group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("Members = %+v, want exactly one", got)
	}
	if n := domain.UTF16Len(got[0].Name); n != domain.MaxDisplayNameLength {
		t.Errorf("member name at %d units, want exactly %d", n, domain.MaxDisplayNameLength)
	}
}

// TestMembers_DropsAnOversizedMemberID reproduces a service that
// reports a member id with no length of its own, unlike a name: ids
// are capped the same way a mention's UserID is (domain.CapRemoteID),
// dropped entirely rather than truncated, since a cut id could read as
// a different, shorter real one.
func TestMembers_DropsAnOversizedMemberID(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	group := f.conversation(t, "group", "Group", domain.KindGroup)
	f.members.members = []domain.Member{{ID: strings.Repeat("i", domain.MaxRemoteIDLength+1), Name: "Nadia"}}

	got, err := f.commands.Members(t.Context(), group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "" {
		t.Errorf("Members = %+v, want the oversized id dropped to \"\"", got)
	}
}

// TestMembers_CapsTheReplyToAByteBudget reproduces a group a hostile
// or compromised admin inflated to the maximum member count, each at
// its own per-field caps: the reply must still fit under
// domain.MaxMembersPageBytes, the same byte budget conversations.list
// gets, rather than growing without bound.
func TestMembers_CapsTheReplyToAByteBudget(t *testing.T) {
	t.Parallel()

	f := newFixture(t, false)
	group := f.conversation(t, "group", "Group", domain.KindGroup)

	members := make([]domain.Member, domain.MaxGroupMembers)
	for i := range members {
		members[i] = domain.Member{ID: strings.Repeat("i", domain.MaxRemoteIDLength), Name: strings.Repeat("n", domain.MaxDisplayNameLength)}
	}
	f.members.members = members

	got, err := f.commands.Members(t.Context(), group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatalf("Members returned 0, want at least one member kept")
	}

	size, err := domain.EncodedSize(got)
	if err != nil {
		t.Fatal(err)
	}
	if size > domain.MaxMembersPageBytes {
		t.Errorf("Members reply encodes to %d bytes, want <= %d", size, domain.MaxMembersPageBytes)
	}
}
