// Identical stacks recur in every request of an endpoint; views add them up before walking their frames.

package profile

import "slices"

// Profile merges the stacks of the selected requests into one tree, rooted at a synthetic node.
// pathSums adds up stacks of the same frames. The same frames recur in every request of an endpoint: summed
// first, each distinct path is walked once instead of once per request.
type pathSums struct {
	byHash map[uint64]*pathSum
	paths  []*pathSum
}

type pathSum struct {
	ids                         []uint32
	wallNs, cpuNs, samples, mem uint64
	next                        *pathSum // of the same hash
}

// pathHash hashes frame numbers (FNV-1a over whole numbers), once per stack and numbering: see Stack.idsHash.
func pathHash(ids []uint32) uint64 {
	hash := uint64(len(ids))
	for _, id := range ids {
		hash = (hash ^ uint64(id)) * 0x100000001b3
	}
	return hash
}

func (ps *pathSums) add(ids []uint32, hash, wallNs, cpuNs, samples, mem uint64) {
	if ps.byHash == nil {
		ps.byHash = map[uint64]*pathSum{}
	}
	sum := ps.byHash[hash]
	for sum != nil && !slices.Equal(sum.ids, ids) {
		sum = sum.next
	}
	if sum == nil {
		sum = &pathSum{ids: ids, next: ps.byHash[hash]}
		ps.byHash[hash] = sum
		ps.paths = append(ps.paths, sum)
	}
	sum.wallNs += wallNs
	sum.cpuNs += cpuNs
	sum.samples += samples
	sum.mem += mem
}
