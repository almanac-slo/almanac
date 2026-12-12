package agentprotocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

// Message is a validated Envelope with a concrete payload type.
type Message interface {
	Validate() error
	agentMessage()
}

func (e Envelope[T]) agentMessage() {}

func (e Envelope[T]) Validate() error {
	_, err := e.message()
	return err
}

// Decode preserves additive fields for callers that need the original payload.
func Decode(data []byte) (Envelope[jsontext.Value], error) {
	var raw Envelope[jsontext.Value]
	if _, err := decode(data, &raw); err != nil {
		return Envelope[jsontext.Value]{}, err
	}
	return raw, nil
}

func DecodeMessage(data []byte) (Message, error) {
	var raw Envelope[jsontext.Value]
	return decode(data, &raw)
}

func decode(data []byte, raw *Envelope[jsontext.Value]) (Message, error) {
	if len(data) == 0 {
		return nil, invalidField("envelope")
	}
	if len(data) > MaxMessageBytes {
		return nil, ErrMessageTooLarge
	}
	if json.Unmarshal(data, raw) != nil {
		return nil, fmt.Errorf("%w: malformed JSON envelope", ErrInvalidMessage)
	}
	return raw.message()
}

func (e Envelope[T]) message() (Message, error) {
	msg := Envelope[any]{Kind: e.Kind, MessageID: e.MessageID, SessionGeneration: e.SessionGeneration, Payload: e.Payload}
	switch e.Kind {
	case KindHello:
		return checked[Hello](msg, "hello.payload", "protocol_versions", "software_version", "capabilities", "resume_token", "request_nonce")
	case KindWelcome:
		return checked[Welcome](msg, "welcome.payload", "protocol", "request_nonce", "server_time", "agent_id", "configuration_revision", "renewal_sequence", "heartbeat_interval_ms", "execution_lease")
	case KindHeartbeat:
		return checked[Heartbeat](msg, "heartbeat.payload", "request_nonce", "applied_configuration_revision", "scheduler", "collection_progress", "lease_id", "renewal_sequence")
	case KindHeartbeatAck:
		return checked[HeartbeatAck](msg, "heartbeat_ack.payload", "request_nonce", "execution_lease", "renewal_sequence")
	case KindConfigurationChanged:
		return checked[ConfigurationChanged](msg, "configuration_changed.payload", "desired_configuration_revision")
	case KindConfigurationApplied:
		return checked[ConfigurationApplied](msg, "configuration_applied.payload", "configuration_revision")
	case KindConfigurationFailed:
		return checked[ConfigurationFailed](msg, "configuration_failed.payload", "configuration_revision", "failure_code")
	case KindDiagnosticRequest:
		return checked[DiagnosticRequest](msg, "diagnostic_request.payload", "diagnostic_id", "agent_id", "operation", "deadline_at", "datasource")
	case KindDiagnosticResult:
		return checked[DiagnosticResult](msg, "diagnostic_result.payload", "diagnostic_id", "state", "series")
	case KindDiagnosticCancel:
		return checked[DiagnosticCancel](msg, "diagnostic_cancel.payload", "diagnostic_id")
	case KindShutdown:
		return checked[Shutdown](msg, "shutdown.payload", "reason")
	case KindRevoked:
		return checked[Revoked](msg, "revoked.payload", "reason")

	default:
		return nil, fmt.Errorf("%w: %w", ErrInvalidMessage, ErrUnknownKind)
	}
}

func checked[T interface{ Validate() error }](e Envelope[any], field string, required ...string) (Message, error) {
	if e.MessageID == "" || len(e.MessageID) > MaxEnvelopeIDLength {
		return nil, invalidField("message_id")
	}
	if _, err := positiveDecimal(e.SessionGeneration, true); err != nil || e.Kind != KindHello && e.SessionGeneration == InitialGeneration {
		return nil, invalidField("session_generation")
	}
	payload, ok := e.Payload.(T)
	if !ok {
		raw, wire := e.Payload.(jsontext.Value)
		if !wire {
			return nil, invalidField(field)
		}
		if err := requireFields(raw, required...); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &payload) != nil {
			return nil, invalidField(field)
		}
		if result, ok := any(payload).(DiagnosticResult); ok && result.Series == nil {
			return nil, invalidField("diagnostic_result.series")
		}
	}
	if err := payload.Validate(); err != nil {
		return nil, err
	}
	switch value := any(payload).(type) {
	case Welcome:
		if value.ExecutionLease.SessionGeneration != e.SessionGeneration || value.ExecutionLease.ConfigurationRevision != value.ConfigurationRevision || value.ExecutionLease.AgentID != value.AgentID {
			return nil, invalidField("welcome.execution_lease_binding")
		}
	case HeartbeatAck:
		if value.ExecutionLease.SessionGeneration != e.SessionGeneration {
			return nil, invalidField("heartbeat_ack.execution_lease_binding")
		}
	}
	return Envelope[T]{Kind: e.Kind, MessageID: e.MessageID, SessionGeneration: e.SessionGeneration, Payload: payload}, nil
}
func requireFields(raw jsontext.Value, names ...string) error {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return invalidField("payload")
	}
	for _, name := range names {
		if _, ok := fields[name]; !ok {
			return invalidField("payload.required_field")
		}
	}
	return nil
}
