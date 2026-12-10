// Library grouping: frames outside the application's namespaces are folded into their library.

package profile

import "strings"

// libraryOf is the first namespace segment of a frame ("Doctrine" for "Doctrine\DBAL\Connection::executeQuery"),
// or "" for what belongs to no library: global functions, PHP's own classes, {main}, includes, closures.
func libraryOf(frame string) string {
	if strings.HasPrefix(frame, "{") || strings.HasPrefix(frame, "include ") {
		return ""
	}
	if i := strings.IndexByte(frame, '\\'); i > 0 {
		if j := strings.Index(frame, "::"); j < 0 || i < j {
			return frame[:i]
		}
	}
	return ""
}

// groupedFrames are the frames of st through groupLibraries, worked out once per stack and set of application
// namespaces.
func (s *Store) groupedFrames(st *Stack) []string {
	if st.groupedOfApp != s.appVersion {
		st.grouped = groupLibraries(st.Frames, s.appNamespaces)
		st.groupedOfApp = s.appVersion
	}
	return st.grouped
}

// groupedFrameIDs number the frames of groupedFrames, worked out once per stack and numbering.
func (s *Store) groupedFrameIDs(st *Stack) []uint32 {
	grouped := s.groupedFrames(st)
	if st.groupedIDsGen != s.namesGen || st.groupedIDsOfApp != st.groupedOfApp {
		st.groupedIDs = st.groupedIDs[:0]
		for _, f := range grouped {
			st.groupedIDs = append(st.groupedIDs, s.nameID(f))
		}
		st.groupedIDsHash = pathHash(st.groupedIDs)
		st.groupedIDsGen, st.groupedIDsOfApp = s.namesGen, st.groupedOfApp
	}
	return st.groupedIDs
}

// groupLibraries replaces each run of three or more consecutive library frames (namespaced code outside the
// application's namespaces, whatever the library) by its first frame, a frame naming the libraries crossed,
// and its last frame. The way into the libraries and the way out stay visible (Kernel::handle … the
// controller, a template … the next template, Repository::findBy … the query); the plumbing in between,
// which differs from request to request and splits the graph, does not.
func groupLibraries(frames []string, app map[string]bool) []string {
	isLibrary := func(frame string) bool {
		lib := libraryOf(frame)
		return lib != "" && !app[lib]
	}
	out := make([]string, 0, len(frames))
	for i := 0; i < len(frames); {
		j := i + 1
		for isLibrary(frames[i]) && j < len(frames) && isLibrary(frames[j]) {
			j++
		}
		if j-i < 3 {
			out = append(out, frames[i:j]...)
			i = j
			continue
		}
		var libs []string
		for _, f := range frames[i:j] {
			if lib := libraryOf(f); len(libs) == 0 || libs[len(libs)-1] != lib {
				libs = append(libs, lib)
			}
		}
		out = append(out, frames[i], strings.Join(libs, " › ")+" …", frames[j-1])
		i = j
	}
	return out
}
