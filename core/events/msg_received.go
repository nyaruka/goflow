package events

import "github.com/nyaruka/goflow/core"

func init() {
	registerType(TypeMsgReceived, func() Event { return &MsgReceived{} })
}

// TypeMsgReceived is a constant for incoming messages
const TypeMsgReceived string = "msg_received"

// MsgReceived events are sent by the caller to tell the engine that a message was received from
// the contact and that it should try to resume the session. A message spoken or keyed in during a call
// references that call.
//
//	{
//	  "uuid": "0197b335-6ded-79a4-95a6-3af85b57f108",
//	  "type": "msg_received",
//	  "created_on": "2006-01-02T15:04:05Z",
//	  "msg": {
//	    "uuid": "2d611e17-fb22-457f-b802-b8f7ec5cda5b",
//	    "channel": {"uuid": "61602f3e-f603-4c70-8a8f-c477505bf4bf", "name": "Twilio"},
//	    "urn": "tel:+12065550100",
//	    "text": "hi there",
//	    "attachments": ["https://s3.amazon.com/mybucket/attachment.jpg"]
//	  }
//	}
//
// @event msg_received
type MsgReceived struct {
	BaseEvent

	Msg        *core.MsgIn     `json:"msg" validate:"required"`
	TicketUUID core.TicketUUID `json:"ticket_uuid,omitempty"    validate:"omitempty,uuid"`
	CallUUID   core.CallUUID   `json:"call_uuid,omitempty"      validate:"omitempty,uuid"`
}

// NewMsgReceived creates a new incoming msg event for the passed in channel, URN and text
func NewMsgReceived(msg *core.MsgIn, ticketUUID core.TicketUUID, callUUID core.CallUUID) *MsgReceived {
	return &MsgReceived{
		BaseEvent:  NewBaseEvent(TypeMsgReceived),
		Msg:        msg,
		TicketUUID: ticketUUID,
		CallUUID:   callUUID,
	}
}

var _ Event = (*MsgReceived)(nil)
