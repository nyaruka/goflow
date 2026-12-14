package engine

import (
	"context"

	"github.com/nyaruka/goflow/flows"
)

// MakeRequests makes each service request the given session is suspended at with the engine's own services, and
// continues the session with its response, until the session is no longer suspended. It returns the given sprint
// joined with the parts which followed it.
func MakeRequests(ctx context.Context, session flows.Session, sprint flows.Sprint) (flows.Sprint, error) {
	for pending := session.PendingRequest(); pending != nil; pending = session.PendingRequest() {
		response := flows.DoRequest(ctx, session.Engine().Services(), session.Assets(), pending.Request)

		next, err := session.Respond(ctx, pending.UUID, response)
		if err != nil {
			return sprint, err
		}

		sprint = JoinSprints(sprint, next)
	}
	return sprint, nil
}

// JoinSprints joins the parts of a sprint which was suspended at service requests into a single sprint
func JoinSprints(parts ...flows.Sprint) flows.Sprint {
	joined := continueSprint(parts[0].UUID(), parts[0].IsInitial())

	for _, part := range parts {
		joined.events = append(joined.events, part.Events()...)
		joined.segments = append(joined.segments, part.Segments()...)
		for _, f := range part.Flows() {
			joined.logFlow(f)
		}
	}
	return joined
}
