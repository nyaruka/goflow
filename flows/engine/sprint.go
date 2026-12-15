package engine

import (
	"time"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
)

type segment struct {
	flow        flows.Flow
	node        flows.Node
	exit        flows.Exit
	operand     string
	destination flows.Node
	time        time.Time
}

func (s *segment) Flow() flows.Flow        { return s.flow }
func (s *segment) Node() flows.Node        { return s.node }
func (s *segment) Exit() flows.Exit        { return s.exit }
func (s *segment) Operand() string         { return s.operand }
func (s *segment) Destination() flows.Node { return s.destination }
func (s *segment) Time() time.Time         { return s.time }

type segmentEnvelope struct {
	FlowUUID        assets.FlowUUID `json:"flow_uuid"`
	NodeUUID        core.NodeUUID   `json:"node_uuid"`
	ExitUUID        flows.ExitUUID  `json:"exit_uuid"`
	Operand         string          `json:"operand,omitempty"`
	DestinationUUID core.NodeUUID   `json:"destination_uuid,omitempty"`
	Time            time.Time       `json:"time"`
}

func (s *segment) MarshalJSON() ([]byte, error) {
	return jsonx.Marshal(&segmentEnvelope{
		FlowUUID:        s.flow.UUID(),
		NodeUUID:        s.node.UUID(),
		ExitUUID:        s.exit.UUID(),
		Operand:         s.operand,
		DestinationUUID: s.destination.UUID(),
		Time:            s.time,
	})
}

var _ flows.Segment = (*segment)(nil)

type sprint struct {
	uuid      flows.SprintUUID
	isInitial bool
	steps     int
	events    []events.Event
	segments  []flows.Segment
	flows     []flows.Flow
}

// creates a new empty sprint
func newEmptySprint(isInitial bool) *sprint {
	return continueSprint(flows.SprintUUID(uuids.NewV4()), isInitial)
}

// creates a new empty part of the sprint with the given UUID, which continues after a session was suspended
func continueSprint(uuid flows.SprintUUID, isInitial bool) *sprint {
	return &sprint{
		uuid:      uuid,
		isInitial: isInitial,
		events:    make([]events.Event, 0, 10),
		segments:  make([]flows.Segment, 0, 10),
		flows:     make([]flows.Flow, 0, 1),
	}
}

func (s *sprint) UUID() flows.SprintUUID    { return s.uuid }
func (s *sprint) IsInitial() bool           { return s.isInitial }
func (s *sprint) Events() []events.Event    { return s.events }
func (s *sprint) Segments() []flows.Segment { return s.segments }
func (s *sprint) Flows() []flows.Flow       { return s.flows }

func (s *sprint) logEvent(e events.Event) {
	s.events = append(s.events, e)
}

// returns a logger which stamps events with the given step
func (s *sprint) stepLogger(step flows.Step) events.EventLogger {
	return func(e events.Event) {
		e.SetStep(eventStep(step))
		s.logEvent(e)
	}
}

func (s *sprint) logSegment(flow flows.Flow, node flows.Node, exit flows.Exit, operand string, dest flows.Node) {
	s.segments = append(s.segments, &segment{
		flow:        flow,
		node:        node,
		exit:        exit,
		operand:     operand,
		destination: dest,
		time:        dates.Now(),
	})
}

func (s *sprint) logFlow(flow flows.Flow) {
	if len(s.flows) == 0 || s.flows[len(s.flows)-1].UUID() != flow.UUID() {
		s.flows = append(s.flows, flow)
	}
}

var _ flows.Sprint = (*sprint)(nil)
