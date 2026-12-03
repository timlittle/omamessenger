package app

import (
	"context"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// Members lists a conversation's current members, for the composer's
// @-mention picker. It returns an empty list, rather than an error, for
// a direct chat or a service that does not list members: a picker with
// nothing to show is a normal outcome, not something the user needs
// told about.
func (c *Commands) Members(ctx context.Context, conversationID string) ([]domain.Member, error) {
	conv, err := c.store.Conversation(ctx, conversationID)
	if err != nil {
		return nil, err
	}

	if c.members == nil || conv.Kind != domain.KindGroup {
		return []domain.Member{}, nil
	}

	members, err := c.members.Members(ctx, conv)
	if members == nil {
		members = []domain.Member{}
	}
	// A group's own membership is reported by whichever service owns
	// it, which a hostile or compromised group admin could inflate
	// without bound; cap what reaches the mention picker (see
	// domain.MaxGroupMembers), each member's own id the same way a
	// mention's UserID is capped (domain.CapRemoteID), and each
	// member's own name the same way SanitizeIncoming caps a message's
	// SenderName.
	if len(members) > domain.MaxGroupMembers {
		members = members[:domain.MaxGroupMembers]
	}
	for i, member := range members {
		members[i].ID = domain.CapRemoteID(member.ID)
		members[i].Name = domain.CapDisplayName(member.Name)
	}

	// The per-member caps above still leave a reply of up to
	// MaxGroupMembers rows unbounded in total: give it the same byte
	// budget conversations.list's own reply gets.
	members, _ = domain.TrimMembersToBudget(members, domain.MaxMembersPageBytes)

	return members, err
}
