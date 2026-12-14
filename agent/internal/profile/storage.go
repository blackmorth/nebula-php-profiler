// Loops that ask a remote storage whether files exist: each check is an HTTP call, easy to write by accident since
// the same code costs nothing on a local disk.

package profile

import (
	"slices"
	"strings"
)

// storageCheck is a way of asking a storage whether a file exists, with what to do when it is done in a loop.
type storageCheck struct {
	match func(frame string) bool
	what  string // followed by how many times and from where
	fix   string
}

// storageChecks: the most specific first, since an image library asks through a file system library.
var storageChecks = []storageCheck{
	{match: prefix("Liip\\ImagineBundle\\Imagine\\Cache\\CacheManager::isStored"),
		what: "LiipImagine asks the storage whether a thumbnail exists",
		fix: "Remember the answers: declare Liip's PsrCacheResolver around the storage's resolver (arguments: a cache pool such as " +
			"@cache.app, and @liip_imagine.cache.resolver.<name>; tag: liip_imagine.cache.resolver with resolver: cached), then " +
			"liip_imagine.cache: cached. Only thumbnails that exist are remembered: make them when a picture is added " +
			"(liip:imagine:cache:resolve) rather than on their first view."},
	{match: func(f string) bool {
		return strings.HasPrefix(f, "League\\Flysystem\\") && (strings.HasSuffix(f, "::fileExists") || strings.HasSuffix(f, "::has")) ||
			strings.HasPrefix(f, "Aws\\S3\\") && (strings.HasSuffix(f, "::doesObjectExist") || strings.HasSuffix(f, "::doesObjectExistV2")) ||
			f == "Illuminate\\Filesystem\\FilesystemAdapter::exists"
	},
		what: "The storage is asked whether a file exists",
		fix: "On a remote storage each check is an HTTP call. Keep what was stored in the database or a cache, filled when the " +
			"file is written, or list the directory once; when the file is nearly always there, use its URL without checking."},
}

// storageCheckIn finds the storage check a stack goes through.
func storageCheckIn(stack []string) (storageCheck, bool) {
	for _, check := range storageChecks {
		if slices.ContainsFunc(stack, check.match) {
			return check, true
		}
	}
	return storageCheck{}, false
}

func isStorageCheck(frame string) bool {
	for _, check := range storageChecks {
		if check.match(frame) {
			return true
		}
	}
	return false
}
