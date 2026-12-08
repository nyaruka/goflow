package events

import "github.com/nyaruka/goflow/core"

func init() {
	registerType(TypeIVRCreated, func() Event { return &IVRCreated{} })
}

// TypeIVRCreated is a constant for IVR created events
const TypeIVRCreated string = "ivr_created"

// IVRCreated events are created when an action wants to send an IVR response to the current contact, and reference
// the call it's spoken in.
//
//	{
//	  "uuid": "0197b335-6ded-79a4-95a6-3af85b57f108",
//	  "type": "ivr_created",
//	  "created_on": "2006-01-02T15:04:05Z",
//	  "msg": {
//	    "uuid": "2d611e17-fb22-457f-b802-b8f7ec5cda5b",
//	    "channel": {"uuid": "61602f3e-f603-4c70-8a8f-c477505bf4bf", "name": "Twilio"},
//	    "urn": "tel:+12065550100",
//	    "text": "hi there",
//	    "attachments": ["audio:https://s3.amazon.com/mybucket/attachment.m4a"],
//	    "locale": "eng-US"
//	  },
//	  "call_uuid": "0198ce92-ff2f-7b07-b158-b21ab168ebba"
//	}
//
// @event ivr_created
type IVRCreated struct {
	BaseEvent

	Msg      *core.MsgOut  `json:"msg" validate:"required"`
	CallUUID core.CallUUID `json:"call_uuid,omitempty" validate:"omitempty,uuid"`
}

// NewIVRCreated creates a new IVR created event
func NewIVRCreated(msg *core.MsgOut, callUUID core.CallUUID) *IVRCreated {
	return &IVRCreated{
		BaseEvent: NewBaseEvent(TypeIVRCreated),
		Msg:       msg,
		CallUUID:  callUUID,
	}
}
