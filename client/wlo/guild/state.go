package guild

import "wonderland-gonline/internal/protocol"

const (
	rankMember byte = iota
	rankViceLeader
	rankLeader
)

type Member struct {
	ID      uint32
	Name    string
	Level   byte
	Job     byte
	Element byte
	Rank    byte
	Online  bool
}

type State struct {
	Name    string
	Icon    uint32
	Leader  string
	Members []Member
	Notice  string
	Loaded  bool
}

func (s *State) Reset() { *s = State{} }

func (s *State) InGuild() bool {
	return s.Loaded && s.Name != "" && len(s.Members) > 0
}

// Apply handles the server's AC39 roster and no-membership reply.
func (s *State) Apply(p []byte) bool {
	if len(p) < 2 || p[0] != protocol.CommandGuild {
		return false
	}

	switch p[1] {
	case protocol.GuildJournal:
		if len(p) != 3 || p[2] != 0 {
			return false
		}
		s.Reset()
		return true
	case protocol.GuildMemberList:
		if len(p) != 3 || p[2] != 0 {
			return false
		}
		s.Reset()
		s.Loaded = true
		return true
	case protocol.GuildRoster:
		r := protocol.NewReader(p[2:])
		name, icon, leader := r.String(), r.U32(), r.String()
		count := r.U8()
		if r.Err() != nil || name == "" || leader == "" || count == 0 {
			return false
		}
		members := make([]Member, 0, int(count))
		seen := make(map[uint32]struct{}, int(count))
		leaderFound := false
		for i := 0; i < int(count); i++ {
			member := Member{
				ID:      r.U32(),
				Name:    r.String(),
				Level:   r.U8(),
				Job:     r.U8(),
				Element: r.U8(),
				Rank:    r.U8(),
			}
			online := r.U8()
			if r.Err() != nil || member.ID == 0 || member.Name == "" || member.Rank > rankLeader || online > 1 {
				return false
			}
			if _, exists := seen[member.ID]; exists {
				return false
			}
			seen[member.ID] = struct{}{}
			member.Online = online == 1
			leaderFound = leaderFound || member.Name == leader
			members = append(members, member)
		}
		notice := r.String()
		if r.Err() != nil || r.Remaining() != 0 || !leaderFound {
			return false
		}
		*s = State{Name: name, Icon: icon, Leader: leader, Members: members, Notice: notice, Loaded: true}
		return true
	default:
		return false
	}
}
