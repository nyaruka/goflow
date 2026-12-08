package inputs_test

import (
	"encoding/json"
	"testing"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/excellent/types"
	"github.com/nyaruka/goflow/flows/inputs"
	"github.com/nyaruka/goflow/test"
	"github.com/nyaruka/goflow/utils"

	"github.com/stretchr/testify/assert"
)

func TestMsgInput(t *testing.T) {
	test.MockUniverse()

	_, session, _ := test.NewSessionBuilder().MustBuild()
	env := session.Environment()

	channel := session.Assets().Channels().Get("57f1078f-88aa-46f4-a59a-948a5739c03d")

	msgEvt := events.NewMsgReceived(core.NewMsgIn(
		urns.URN("tel:+12345550102"),
		assets.NewChannelReference("57f1078f-88aa-46f4-a59a-948a5739c03d", "Vonage Channel"),
		"Hi there!",
		[]utils.Attachment{
			"image/jpg:http://example.com/test.jpg",
			"video/mp4:http://example.com/test.mp4",
		},
		"ext12345",
		json.RawMessage(`{"service": "checkup", "count": 2}`),
	), "", "")

	input := inputs.NewMsg(session.Assets(), msgEvt)
	assert.Equal(t, "msg", input.Type())
	assert.Equal(t, string(msgEvt.UUID()), string(input.UUID()))
	assert.Equal(t, channel, input.Channel())
	assert.Equal(t, msgEvt.CreatedOn(), input.CreatedOn())

	// check use in expressions
	test.AssertXEqual(t, types.NewXObject(map[string]types.XValue{
		"__default__": types.NewXText("Hi there!\nhttp://example.com/test.jpg\nhttp://example.com/test.mp4"),
		"type":        types.NewXText("msg"),
		"uuid":        types.NewXText(string(msgEvt.UUID())),
		"channel":     core.Context(env, channel),
		"created_on":  types.NewXDateTime(input.CreatedOn()),
		"urn":         types.NewXText("tel:+12345550102"),
		"text":        types.NewXText("Hi there!"),
		"attachments": types.NewXArray(types.NewXText("image/jpg:http://example.com/test.jpg"), types.NewXText("video/mp4:http://example.com/test.mp4")),
		"external_id": types.NewXText("ext12345"),
		"payload": types.NewXObject(map[string]types.XValue{
			"service": types.NewXText("checkup"),
			"count":   types.RequireXNumberFromString("2"),
		}),
	}), core.Context(env, input))

	// a msg without a payload has an empty payload object in its context
	noPayloadEvt := events.NewMsgReceived(core.NewMsgIn(
		urns.URN("tel:+12345550102"),
		assets.NewChannelReference("57f1078f-88aa-46f4-a59a-948a5739c03d", "Vonage Channel"),
		"Hi there!",
		nil,
		"",
		nil,
	), "", "")
	noPayloadInput := inputs.NewMsg(session.Assets(), noPayloadEvt)
	noPayloadContext, _ := core.Context(env, noPayloadInput).(*types.XObject)
	payload, _ := noPayloadContext.Get("payload")
	test.AssertXEqual(t, types.XObjectEmpty, payload)

	// check marshaling to JSON
	marshaled, err := jsonx.Marshal(input)
	assert.NoError(t, err)
	assert.Equal(t, `{"type":"msg","uuid":"01969b47-76cb-76f8-89aa-1577771fa183","channel":{"uuid":"57f1078f-88aa-46f4-a59a-948a5739c03d","name":"Android Channel"},"created_on":"2025-05-04T12:31:15.123456789Z","urn":"tel:+12345550102","text":"Hi there!","attachments":["image/jpg:http://example.com/test.jpg","video/mp4:http://example.com/test.mp4"],"external_id":"ext12345","payload":{"service":"checkup","count":2}}`, string(marshaled))
}
