// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"

	"github.com/homelabza/skirl/internal/store"
)

// InboxTopics returns the caller's subscribed topics that they may read
// now. A subscription alone never grants reading: a topic made private, or
// a user demoted, drops out here whatever the subscription table says.
func (s *Service) InboxTopics(ctx context.Context, id Identity) ([]store.SubscribedTopic, error) {
	if id.User == nil {
		return nil, nil
	}
	subs, err := s.store.Subscriptions(ctx, s.ws, id.UserID())
	if err != nil {
		return nil, err
	}
	a := id.Actor()
	out := subs[:0]
	for _, st := range subs {
		if a.May(Read, TopicFacts{Exists: true, ID: st.ID, Visibility: st.Visibility, Grant: st.Grant}) {
			out = append(out, st)
		}
	}
	return out, nil
}
