package domain

const RecentConnectionLimit = 5

// SQLiteFileConnection identifies a local SQLite file by its absolute path.
const SQLiteFileConnection = "sqlite-file"

// RecentConnections lists saved profiles and local SQLite files from most to least recently opened.
type RecentConnections []ConnectionRef

func (r RecentConnections) Remember(ref ConnectionRef) RecentConnections {
	if len(r) > 0 && r[0] == ref {
		return r
	}
	next := make(RecentConnections, 0, min(len(r)+1, RecentConnectionLimit))
	next = append(next, ref)
	for _, previous := range r {
		if len(next) == RecentConnectionLimit {
			break
		}
		if previous != ref {
			next = append(next, previous)
		}
	}
	return next
}
