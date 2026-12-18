package whatsapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Kinds are the kinds of events of a number, each made of some of Evolution
// Go's events. Each becomes the event type whatsapp.<slug>.<kind>.
var Kinds = []string{
	"mensagem",  // Message, ButtonClick: what arrives, from others
	"enviada",   // SendMessage, and Message from the number itself (sent from the phone)
	"leitura",   // Receipt
	"presenca",  // Presence, ChatPresence: online, typing
	"conversa",  // Archive
	"historico", // HistorySync, OfflineSyncCompleted
	"chamada",   // CallOffer, CallAccept, CallTerminate, CallOfferNotice, CallRelayLatency
	"conexao",   // Connected, PairSuccess, TemporaryBan, LoggedOut, ConnectFailure, Disconnected
	"etiqueta",  // LabelEdit, LabelAssociationChat, LabelAssociationMessage
	"contato",   // Contact, PushName
	"perfil",    // Picture, UserAbout
	"grupo",     // GroupInfo, JoinedGroup
	"canal",     // NewsletterJoin, NewsletterLeave
}

// DefaultKinds are those of a new number: presence and history are noisy.
var DefaultKinds = []string{"mensagem", "enviada", "chamada", "grupo", "conexao"}

var kindOf = map[string]string{
	"Message": "mensagem", "ButtonClick": "mensagem", "SendMessage": "enviada", "Receipt": "leitura",
	"Presence": "presenca", "ChatPresence": "presenca", "Archive": "conversa",
	"HistorySync": "historico", "OfflineSyncCompleted": "historico",
	"CallOffer": "chamada", "CallAccept": "chamada", "CallTerminate": "chamada", "CallOfferNotice": "chamada",
	"CallRelayLatency": "chamada",
	"Connected":        "conexao", "PairSuccess": "conexao", "TemporaryBan": "conexao", "LoggedOut": "conexao",
	"ConnectFailure": "conexao", "Disconnected": "conexao",
	"LabelEdit": "etiqueta", "LabelAssociationChat": "etiqueta", "LabelAssociationMessage": "etiqueta",
	"Contact": "contato", "PushName": "contato", "Picture": "perfil", "UserAbout": "perfil",
	"GroupInfo": "grupo", "JoinedGroup": "grupo", "NewsletterJoin": "canal", "NewsletterLeave": "canal",
}

// categoriesOf are the categories of Evolution Go that an instance must send
// for each kind.
var categoriesOf = map[string][]string{
	"mensagem": {"MESSAGE"}, "enviada": {"SEND_MESSAGE", "MESSAGE"}, "leitura": {"READ_RECEIPT"},
	"presenca": {"PRESENCE", "CHAT_PRESENCE"}, "conversa": {"CHAT_PRESENCE"}, "historico": {"HISTORY_SYNC"},
	"chamada": {"CALL"}, "conexao": {"CONNECTION"}, "etiqueta": {"LABEL"}, "contato": {"CONTACT"},
	"perfil": {"PICTURE", "USER_ABOUT"}, "grupo": {"GROUP"}, "canal": {"NEWSLETTER"},
}

// Categories are those an instance must send for the kinds.
func Categories(kinds []string) []string {
	var out []string
	for _, k := range kinds {
		for _, c := range categoriesOf[k] {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// connection tells what an event says of the connection: whether it is up,
// if it says.
func connection(event string) (connected, says bool) {
	switch event {
	case "Connected", "PairSuccess":
		return true, true
	case "TemporaryBan", "LoggedOut", "ConnectFailure", "Disconnected":
		return false, true
	}
	return false, false
}

// MaxContext is the largest event context, in bytes. A bigger one keeps only
// what it is about.
const MaxContext = 100_000

// Event is what Nexus makes of one of Evolution Go's, of a number: its kind,
// "" for none, and the context of the event. A message that arrives says how
// to answer it.
func Event(slug, name string, data json.RawMessage) (kind, context string) {
	kind, fields := Parse(slug, name, data)
	Lean(fields)
	return kind, Context(name, len(data), fields)
}

// Parse is Event before the context becomes JSON, so that more can go in it.
func Parse(slug, name string, data json.RawMessage) (kind string, fields map[string]any) {
	kind = kindOf[name]
	if kind == "" {
		return "", nil // the QR code and the like, which the page shows
	}
	fields = map[string]any{"event": name, "data": prune(data)}
	if name == "Message" {
		var m struct{ Info, Message json.RawMessage }
		var info struct {
			Chat, Sender, SenderAlt, PushName, ID, Timestamp, Type, MediaType, Edit string
			IsFromMe, IsGroup                                                       bool
		}
		if json.Unmarshal(data, &m) == nil && json.Unmarshal(m.Info, &info) == nil {
			m.Message, _ = inline(m.Message) // the media itself goes to the files, not in the event
			if info.IsFromMe {
				kind = "enviada"
			}
			// What matters of info is in fields of its own. The message
			// stays whole here, for its media to be fetched: Lean prunes it.
			inner, parent, how := child(m.Message)
			fields = map[string]any{
				"event": name, "chat": info.Chat, "from": info.Sender, "name": info.PushName, "id": info.ID,
				"from_me": info.IsFromMe, "group": info.IsGroup, "time": info.Timestamp, "type": info.Type,
				"media": info.MediaType, "text": text(inner), "message": m.Message,
			}
			partOf(fields, parent, how)
			if info.SenderAlt != "" {
				fields["from_alt"] = info.SenderAlt // the same person's other address: a number, or a LID
			}
			if info.Edit != "" {
				fields["edit"] = info.Edit
			}
			if q := quoted(m.Message); q != nil {
				fields["quoted"] = q
			}
			if !info.IsFromMe {
				fields["reply"] = "To answer in this chat, emit whatsapp." + slug + ".enviar with the text as its context, or with {\"file\": \"<path in the files>\", \"caption\": \"...\"} to send a file: a photo, video, audio or document."
			}
		}
	}
	return kind, fields
}

// noise are the parts of what WhatsApp sends that only its own apps use:
// keys, hashes, thumbnails, and where the media is on its servers. An agent
// reads the whole of an event, and these were most of it: 5 KB in a video.
var noise = map[string]bool{
	"messageContextInfo": true, "mediaKey": true, "mediaKeyTimestamp": true, "mediaDomainInfo": true,
	"fileSHA256": true, "fileEncSHA256": true, "midQualityFileSHA256": true, "directPath": true, "URL": true,
	"streamingSidecar": true, "scansSidecar": true, "firstScanSidecar": true, "firstScanLength": true, "scanLengths": true,
	"jpegThumbnail": true, "JPEGThumbnail": true, "pngThumbnail": true, "thumbnailDirectPath": true,
	"thumbnailSHA256": true, "thumbnailEncSHA256": true, "waveform": true, "firstFrameSidecar": true,
	"firstFrameLength": true, "staticURL": true, "pairedMediaType": true,
}

// prune takes the noise out of what Evolution Go sent, and any other long
// text with no spaces, which is data and not words.
func prune(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return raw
	}
	b, err := json.Marshal(strip(v))
	if err != nil {
		return raw
	}
	return b
}

func strip(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			if noise[k] {
				delete(v, k)
			} else {
				v[k] = strip(x)
			}
		}
	case []any:
		for i := range v {
			v[i] = strip(v[i])
		}
	case string:
		if len(v) > 400 && !strings.ContainsAny(v, " \n") {
			return fmt.Sprintf("(%d characters of data left out)", len(v))
		}
	}
	return v
}

// Lean prunes the message of an event's fields, once its media was fetched.
// A message whose media wasn't kept stays whole: it is all there is to
// fetch it again with.
func Lean(fields map[string]any) {
	message, ok := fields["message"].(json.RawMessage)
	if _, failed := fields["file_error"]; ok && !failed {
		fields["message"] = prune(message)
	}
}

// child is the message inside one that came as a part of another: WhatsApp
// sends the HD version of a video apart from the video, and each photo of
// an album apart from the first. It returns that message, the id of the one
// it is a part of and how (5 for HD, 1 for an album); or the message itself.
func child(message json.RawMessage) (inner json.RawMessage, parent, how string) {
	var m struct {
		AssociatedChildMessage struct {
			Message json.RawMessage `json:"message"`
		} `json:"associatedChildMessage"`
		MessageContextInfo struct {
			MessageAssociation struct {
				AssociationType  any `json:"associationType"`
				ParentMessageKey struct {
					ID string `json:"ID"`
				} `json:"parentMessageKey"`
			} `json:"messageAssociation"`
		} `json:"messageContextInfo"`
	}
	if json.Unmarshal(message, &m) != nil || len(m.AssociatedChildMessage.Message) == 0 {
		return message, "", ""
	}
	a := m.MessageContextInfo.MessageAssociation
	if a.AssociationType != nil {
		how = fmt.Sprint(a.AssociationType)
	}
	return m.AssociatedChildMessage.Message, a.ParentMessageKey.ID, how
}

// partOf says in an event's fields that its message came as a part of
// another, and how: what child found.
func partOf(fields map[string]any, parent, how string) {
	if parent == "" {
		return
	}
	fields["part_of"] = parent
	switch how {
	case "5":
		fields["note"] = "This is the HD version of the video in message " + parent + ": the same video in better quality, not a new message. Prefer its file."
	case "1":
		fields["note"] = "This is one of the media of the album that message " + parent + " started."
	default:
		fields["note"] = "This came as a part of message " + parent + "."
	}
}

// quoted is the message that a message answers, if it quotes one: its id,
// who wrote it and its text.
func quoted(message json.RawMessage) map[string]any {
	message, _, _ = child(message)
	var parts map[string]json.RawMessage
	if json.Unmarshal(message, &parts) != nil {
		return nil
	}
	for name, part := range parts {
		var p struct {
			ContextInfo struct {
				StanzaID      string          `json:"stanzaID"`
				Participant   string          `json:"participant"`
				QuotedMessage json.RawMessage `json:"quotedMessage"`
			} `json:"contextInfo"`
		}
		if strings.HasSuffix(name, "Message") && json.Unmarshal(part, &p) == nil && len(p.ContextInfo.QuotedMessage) > 0 {
			return map[string]any{"id": p.ContextInfo.StanzaID, "from": p.ContextInfo.Participant, "text": text(p.ContextInfo.QuotedMessage)}
		}
	}
	return nil
}

// Context is the JSON of the fields. When it is too big, it keeps the small
// ones, so that a message can still be answered, and says what was left out.
func Context(name string, size int, fields map[string]any) string {
	b, err := json.Marshal(fields)
	if err == nil && len(b) <= MaxContext {
		return string(b)
	}
	small := map[string]any{"event": name, "cut": true}
	var left []string
	for k, v := range fields {
		switch v := v.(type) {
		case string:
			if len(v) > 2000 {
				v = v[:2000] + "…"
			}
			small[k] = v
		case bool, int, int64, float64, nil:
			small[k] = v
		default:
			left = append(left, k)
		}
	}
	slices.Sort(left)
	small["note"] = fmt.Sprintf("the event had %d bytes, more than Nexus keeps (%d): it left out %s", size, MaxContext, strings.Join(left, ", "))
	b, _ = json.Marshal(small)
	return string(b)
}

// inline takes out of a message the media that Evolution Go may put in it,
// in base64, and returns it apart.
func inline(message json.RawMessage) (json.RawMessage, string) {
	var parts map[string]json.RawMessage
	if json.Unmarshal(message, &parts) != nil || parts["base64"] == nil {
		return message, ""
	}
	var media string
	json.Unmarshal(parts["base64"], &media)
	delete(parts, "base64")
	b, err := json.Marshal(parts)
	if err != nil {
		return message, ""
	}
	return b, media
}

// mediaKinds are the parts of a message whose media Evolution Go downloads.
var mediaKinds = []string{"imageMessage", "audioMessage", "videoMessage", "documentMessage", "stickerMessage"}

// mediaOf tells which media a message has, and the name of its file if it
// is a document.
func mediaOf(message json.RawMessage) (part, fileName string) {
	var parts map[string]json.RawMessage
	if json.Unmarshal(message, &parts) != nil {
		return "", ""
	}
	for _, k := range mediaKinds {
		if p, ok := parts[k]; ok {
			var doc struct{ FileName string }
			json.Unmarshal(p, &doc)
			return k, doc.FileName
		}
	}
	return "", ""
}

// text is the text of a message, or the caption of its media.
func text(message json.RawMessage) string {
	var parts map[string]json.RawMessage
	if json.Unmarshal(message, &parts) != nil {
		return ""
	}
	var s string
	if json.Unmarshal(parts["conversation"], &s) == nil && s != "" {
		return s
	}
	for name, part := range parts {
		var p struct{ Text, Caption string }
		if strings.HasSuffix(name, "Message") && json.Unmarshal(part, &p) == nil {
			if p.Text != "" {
				return p.Text
			}
			if p.Caption != "" {
				return p.Caption
			}
		}
	}
	return ""
}
