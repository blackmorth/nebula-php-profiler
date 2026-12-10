// The store numbers every frame name once (the name table), so that views index functions by number.

package profile

const maxInternedNames = 1 << 20

// intern makes the frames of a new stack share the names already held by the store's other stacks: one copy
// of each name, and merging the stacks of many requests compares names that are mostly the same string, which
// Go tells equal from their address alone.
func (s *Store) intern(frames []string) []string {
	// Names of evicted requests stay; past this many (generated code, eval), start afresh.
	if len(s.nameOf) > maxInternedNames {
		s.resetNames()
	}
	for i, f := range frames {
		frames[i] = s.nameOf[s.nameID(f)]
	}
	return frames
}

func (s *Store) resetNames() {
	s.nameIDs = map[string]uint32{}
	s.nameOf = nil
	s.namesGen++
}

// nameID numbers a name, adding it to the table if new.
func (s *Store) nameID(name string) uint32 {
	if id, ok := s.nameIDs[name]; ok {
		return id
	}
	id := uint32(len(s.nameOf))
	s.nameIDs[name] = id
	s.nameOf = append(s.nameOf, name)
	return id
}

// frameIDs are the numbers of the stack's frames, worked out once per numbering.
func (s *Store) frameIDs(st *Stack) []uint32 {
	if st.idsGen != s.namesGen {
		st.ids = st.ids[:0]
		for _, f := range st.Frames {
			st.ids = append(st.ids, s.nameID(f))
		}
		st.idsHash = pathHash(st.ids)
		st.idsGen = s.namesGen
	}
	return st.ids
}
