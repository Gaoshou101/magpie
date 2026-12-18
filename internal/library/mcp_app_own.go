package library

import "slices"

// An MCP server an agent's own app writes into its config itself (Codex's
// node_repl and cua_repl, run from inside ChatGPT.app) isn't one to bring
// into the library (Found.Own). One brought in before it was told apart
// stayed in library.json and in Applied, and a sync wrote its entry back
// into the agent's config after the app or the user took it out (#10567).
//
// dropAppOwnedServers takes those out as the library is read: the agent is
// left off the server, and the server out of the library once it is on no
// agent. A server given to other agents too stays, the app's agent left
// out of it.
func (l *Library) dropAppOwnedServers() {
	kept := l.MCP[:0]
	for _, s := range l.MCP {
		if s == nil || s.Remote() || len(s.Agents) == 0 {
			kept = append(kept, s)
			continue
		}
		left := make([]string, 0, len(s.Agents))
		for _, id := range s.Agents {
			if !inAgentApp(s.Command, id, "") {
				left = append(left, id)
				continue
			}
			if a := l.Applied[id]; a != nil {
				a.MCP = slices.DeleteFunc(a.MCP, func(n string) bool { return n == s.Name })
			}
		}
		s.Agents = left
		if len(left) > 0 {
			kept = append(kept, s)
		}
	}
	l.MCP = kept
}
