package main

// ─── WHO IS CONNECTED, WITH SEVERAL NODES ────────────────
//
// The room of a share is at the home of the share's owner, terminals are at the home of who
// opened them. An administrator's lists ask every node.

const (
	viewRooms  = "rooms"  // []roomPeople: who is in the rooms (IDs[0] = in one share)
	viewOnline = "online" // []int: the users with a terminal or a seat in a room
)

type roomPeople struct {
	Share int      `json:"share"`
	Keys  []string `json:"keys"` // one for each window, so a person can be in it twice
}

func init() {
	nodeViews[viewRooms] = func(o nodeOrder) interface{} {
		out := []roomPeople{}
		for _, rm := range allRooms() {
			if len(o.IDs) > 0 && rm.shareID != o.IDs[0] {
				continue
			}
			p := roomPeople{Share: rm.shareID, Keys: []string{}}
			rm.mu.Lock()
			for _, x := range rm.parts {
				p.Keys = append(p.Keys, x.sa.PKey)
			}
			rm.mu.Unlock()
			out = append(out, p)
		}
		return out
	}
	nodeViews[viewOnline] = func(nodeOrder) interface{} {
		seen := map[int]bool{}
		terms.Lock()
		for _, t := range terms.m {
			seen[t.UserID] = true
		}
		terms.Unlock()
		for _, rm := range allRooms() {
			rm.mu.Lock()
			for _, p := range rm.parts {
				seen[p.sa.UserID] = true
			}
			rm.mu.Unlock()
		}
		delete(seen, 0)
		return idList(seen)
	}
}

// roomPeopleOf lists who is in the room of a share. Its owner's page asks the node that has the
// room; an administrator can be at another one.
func roomPeopleOf(s ShareLink) []string {
	o := nodeOrder{Do: viewRooms, IDs: []int{s.ID}}
	var list []roomPeople
	if c := cluster; c != nil && !c.homes.isMine(s.OwnerID) {
		list = fromEveryNode[roomPeople](o)
	} else {
		list = nodeViews[viewRooms](o).([]roomPeople)
	}
	var keys []string
	for _, p := range list {
		keys = append(keys, p.Keys...)
	}
	return keys
}

// usersConnected are the users who have something open at some node.
func usersConnected() map[int]bool { return idSet(fromEveryNode[int](nodeOrder{Do: viewOnline})) }
