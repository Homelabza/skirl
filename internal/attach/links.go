// SPDX-License-Identifier: AGPL-3.0-only

package attach

import "github.com/homelabza/skirl/internal/store"

// A file's link is its name here; the database holds only its key,
// store.FileKey of the link (SEC2 DATA4). The service keeps which link
// each key is, from the directory at the start and from what it saves and
// removes since.

// Link is the link of the file whose key (store.FileKey) is key, if the
// file is here.
func (s *Service) Link(key string) (string, bool) {
	s.linkMu.RLock()
	defer s.linkMu.RUnlock()
	link, ok := s.links[key]
	return link, ok
}

func (s *Service) addLink(link string) {
	s.linkMu.Lock()
	s.links[store.FileKey(link)] = link
	s.linkMu.Unlock()
}

func (s *Service) dropLink(key string) {
	s.linkMu.Lock()
	delete(s.links, key)
	s.linkMu.Unlock()
}
