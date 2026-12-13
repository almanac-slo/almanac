// Package agentcmd implements the outbound-only almanac-agent executable.
package agentcmd

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/datasource"
	"github.com/almanac-slo/almanac/internal/secretfile"
	"github.com/almanac-slo/almanac/internal/telemetry"
	"github.com/coder/websocket"
)

const maxTokenBytes = 2048

type options struct {
	backendURL string
	tokenFile  string
	caFile     string
}

type client struct {
	opts                 options
	token                string
	resume               string
	generation           string
	lease                agentprotocol.Lease
	protocol             string
	leaseBaseline        *agentprotocol.ConfigurationSnapshot
	revision             string
	sequence             int64
	pending              *agentprotocol.Heartbeat
	pendingSentAt        time.Time
	pendingServerAtSend  time.Time
	pendingLatestSentAt  time.Time
	leaseDeadline        time.Time
	clockSafe            bool
	agentID              string
	assignments          []agentprotocol.DatasourceAssignment
	slis                 []agentprotocol.SLICollection
	diagnostics          *diagnosticRunner
	collections          *collectionRunner
	serverClock          *serverClockEstimate
	established          bool
	desiredRevision      string
	configurationPending bool
	http                 *http.Client
	diagnosticUploads    chan diagnosticUpload
}

func Run(ctx context.Context, args []string) error {
	tracing, traceErr := telemetry.Start(ctx, "almanac-agent")
	if traceErr != nil {
		return traceErr
	}
	defer func() {
		flush, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = tracing.Shutdown(flush)
	}()
	if len(args) == 0 || args[0] != "run" {
		return errors.New("invalid command")
	}
	flags := flag.NewFlagSet("almanac-agent run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var opts options
	flags.StringVar(&opts.backendURL, "backend-url", "", "HTTPS backend origin")
	flags.StringVar(&opts.tokenFile, "token-file", "", "protected agent credential file")
	flags.StringVar(&opts.caFile, "ca-file", "", "optional additional CA certificate file")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || opts.backendURL == "" || opts.tokenFile == "" {
		return errors.New("invalid command options")
	}
	u, err := url.Parse(opts.backendURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" {
		return errors.New("backend URL must be an HTTPS origin")
	}
	tokenBytes, err := secretfile.Read(opts.tokenFile, maxTokenBytes)
	if err != nil {
		return errors.New("credential file is unavailable")
	}
	token := strings.TrimSpace(string(tokenBytes))
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return errors.New("credential file is invalid")
	}
	client, err := newClient(opts, token)
	if err != nil {
		return err
	}
	client.diagnostics = newDiagnosticRunner(client)
	defer client.diagnostics.close()
	uploadCtx, cancelUploads := context.WithCancel(ctx)
	var uploadWorkers sync.WaitGroup
	client.startDiagnosticUploads(uploadCtx, &uploadWorkers)
	client.collections = newCollectionRunner(client)
	client.collections.start(uploadCtx, &uploadWorkers)
	defer func() {
		cancelUploads()
		uploadWorkers.Wait()
		client.collections.closeSources()
	}()
	return client.run(ctx)
}

func newClient(opts options, token string) (*client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if opts.caFile != "" {
		pem, err := secretfile.ReadCertificate(opts.caFile)
		if err != nil {
			return nil, errors.New("custom CA file is unavailable")
		}
		roots, err := x509.SystemCertPool()
		if err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("custom CA file is invalid")
		}
		transport.TLSClientConfig.RootCAs = roots
	}
	var proof [32]byte
	if _, err := rand.Read(proof[:]); err != nil {
		return nil, errors.New("secure random source unavailable")
	}
	return &client{opts: opts, token: token, resume: base64.RawURLEncoding.EncodeToString(proof[:]), revision: "0", serverClock: &serverClockEstimate{}, clockSafe: true, diagnosticUploads: make(chan diagnosticUpload, maxActiveDiagnostics),
		http: &http.Client{Transport: telemetry.ClientTransport(transport, "agent.backend.request"), Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}}, nil
}

func (c *client) run(ctx context.Context) error {
	backoff := time.Second
	for ctx.Err() == nil {
		c.established = false
		err := c.runSession(ctx)
		if err == nil {
			return nil
		}
		if errors.Is(err, ErrOwnerConflict) || errors.Is(err, ErrReplaced) || errors.Is(err, ErrRevoked) || errors.Is(err, ErrCredential) || errors.Is(err, ErrIncompatible) || errors.Is(err, ErrSessionRejected) {
			return err
		}
		backoff = retryDelay(backoff, c.established)
		if !waitRetry(ctx, backoff) {
			return nil
		}
		backoff = nextBackoff(backoff)
	}
	return nil
}

func waitRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextBackoff(current time.Duration) time.Duration {
	if current >= 16*time.Second {
		return 30 * time.Second
	}
	if current < time.Second {
		return time.Second
	}
	return current * 2
}

func retryDelay(current time.Duration, established bool) time.Duration {
	if established {
		return time.Second
	}
	return current
}

// runSession advertises supported provider profiles and serves one cancellable backend session.
func (c *client) runSession(ctx context.Context) error {
	if c.diagnostics == nil {
		c.diagnostics = newDiagnosticRunner(c)
	}
	u, err := url.Parse(c.opts.backendURL)
	if err != nil {
		return err
	}
	u.Scheme = "wss"
	u.Path = "/api/agent/v1/connect"
	header := http.Header{"Authorization": []string{"Bearer " + c.token}}
	conn, response, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: header, Subprotocols: []string{agentprotocol.ProtocolV2, agentprotocol.ProtocolV1}, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		if response != nil && (response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden) {
			return ErrCredential
		}
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(agentprotocol.MaxMessageBytes)
	nonce, err := newNonce()
	if err != nil {
		return err
	}
	if c.generation == "" {
		c.generation = agentprotocol.InitialGeneration
	}
	messageID, err := newMessageID()
	if err != nil {
		return err
	}
	hello := agentprotocol.Envelope[agentprotocol.Hello]{Kind: agentprotocol.KindHello, MessageID: messageID, SessionGeneration: c.generation,
		Payload: agentprotocol.Hello{SupportsOwnerReplaced: true, ProtocolVersions: []string{agentprotocol.ProtocolV2, agentprotocol.ProtocolV1}, SoftwareVersion: "1.0.0",
			Capabilities: datasource.Capabilities(), ResumeToken: c.resume, RequestNonce: nonce}}
	if err := hello.Validate(); err != nil {
		return err
	}
	helloSentAt := time.Now()
	writeCtx, cancelWrite := context.WithTimeout(ctx, 5*time.Second)
	err = writeJSON(writeCtx, conn, hello)
	cancelWrite()
	if err != nil {
		return err
	}
	helloCtx, cancelHello := context.WithTimeout(ctx, 5*time.Second)
	var welcome agentprotocol.Envelope[agentprotocol.Welcome]
	err = readJSON(helloCtx, conn, &welcome)
	cancelHello()
	welcomeReceivedAt := time.Now()
	if err == nil && welcome.Kind == agentprotocol.KindWelcome && welcome.Payload.Protocol != conn.Subprotocol() {
		return ErrIncompatible
	}
	if err != nil || welcome.Kind != agentprotocol.KindWelcome || welcome.Payload.RequestNonce != nonce {
		if err != nil {
			return err
		}
		return errors.New("backend welcome is invalid")
	}
	c.protocol = welcome.Payload.Protocol
	if welcomeReceivedAt.Sub(helloSentAt) > 5*time.Second {
		return errors.New("backend welcome exceeded the safe lease response window")
	}
	if c.agentID != "" && c.agentID != welcome.Payload.AgentID {
		return errors.New("backend agent identity changed")
	}
	if c.generation != agentprotocol.InitialGeneration && c.generation != welcome.SessionGeneration {
		return errors.New("backend ownership generation changed")
	}
	welcomeSequence, err := parseDecimal(welcome.Payload.RenewalSequence)
	if err != nil || validateWelcomeSequence(c.sequence, c.pending, welcomeSequence) != nil {
		return errors.New("backend renewal state is invalid")
	}
	if previousServerTime := c.serverClockTime(); !previousServerTime.IsZero() && welcome.Payload.ServerTime.Before(previousServerTime) {
		return errors.New("backend time moved backwards")
	}
	candidate := *c
	candidate.agentID = welcome.Payload.AgentID
	candidate.generation = welcome.SessionGeneration
	candidate.revision = welcome.Payload.ConfigurationRevision
	if err := candidate.validateLease(welcome.Payload.ExecutionLease, welcome.Payload.ServerTime); err != nil {
		return err
	}
	deadline, err := leaseDeadlineFromResponse(welcome.Payload.ExecutionLease, welcome.Payload.ServerTime, helloSentAt, welcomeReceivedAt)
	if err != nil {
		return errors.New("execution lease has no conservative remaining validity")
	}
	if !c.pendingSentAt.IsZero() && c.pendingSentAt.Before(helloSentAt) {
		serverAtPendingSend := c.pendingServerAtSend
		if serverAtPendingSend.IsZero() {
			return errors.New("lost heartbeat renewal has no safe send-time clock evidence")
		}
		deadline, err = leaseDeadlineFrom(welcome.Payload.ExecutionLease, serverAtPendingSend, c.pendingSentAt)
		if err != nil || !deadline.After(welcomeReceivedAt) {
			return errors.New("retained execution lease has no conservative remaining validity")
		}
	}
	clockSafe := !serverClockSkewed(welcome.Payload.ServerTime, welcomeReceivedAt) && welcomeReceivedAt.Sub(helloSentAt) <= 5*time.Second
	c.established = true
	c.agentID = candidate.agentID
	c.setServerTimeAt(welcome.Payload.ServerTime, helloSentAt, welcomeReceivedAt)
	c.leaseDeadline = deadline
	c.clockSafe = clockSafe
	c.generation = candidate.generation
	c.lease = welcome.Payload.ExecutionLease
	if c.collections != nil {
		c.collections.SetLeaseAuthority(c.lease, deadline, clockSafe)
		if !clockSafe {
			c.collections.SetPaused(true)
		}
		if c.configurationPending || c.pending != nil {
			c.collections.SetPaused(true)
		}
	}
	// Preserve the local expected sequence until replay resolves a pending
	// heartbeat. A welcome at pending+1 means the prior ack was lost.
	if c.pending == nil {
		c.sequence = welcomeSequence
	}
	if c.pending == nil {
		if err := c.reconcile(ctx, conn); err != nil {
			return err
		}
	} else {
		// A reconnect with an unresolved heartbeat must re-fetch configuration
		// after its ACK before any collection can resume, even at the same revision.
		c.configurationPending = true
	}
	interval := time.Duration(welcome.Payload.HeartbeatIntervalMS) * time.Millisecond
	if c.pending != nil {
		if err := c.writeHeartbeat(ctx, conn); err != nil {
			return err
		}
	}
	type readResult struct {
		raw jsontext.Value
		err error
	}
	reads := make(chan readResult, 1)
	sessionCtx, cancelSession := context.WithCancel(ctx)
	var historical sync.WaitGroup
	if c.collections != nil {
		generation := c.generation
		historical.Go(func() { c.runBackfill(sessionCtx, generation) })
	}
	defer func() {
		cancelSession()
		historical.Wait()
	}()
	go func() {
		for {
			var raw jsontext.Value
			err := readRaw(sessionCtx, conn, &raw)
			select {
			case reads <- readResult{raw: raw, err: err}:
			case <-sessionCtx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	heartbeatTimer := time.NewTimer(interval)
	defer heartbeatTimer.Stop()
	for {
		select {
		case <-ctx.Done():
			return closeAgentSession(conn)
		case result := <-reads:
			if result.err != nil {
				return result.err
			}
			wasPending := c.pending != nil
			if err := c.handleMessage(sessionCtx, conn, result.raw); err != nil {
				return err
			}
			if wasPending && c.pending == nil {
				heartbeatTimer.Reset(interval)
			}
			if c.pending != nil && c.pendingSentAt.IsZero() {
				if err := c.writeHeartbeat(ctx, conn); err != nil {
					return err
				}
			}
		case diagnosticResult := <-c.diagnostics.results:
			canonical, err := diagnosticResult.result.CanonicalJSON()
			if err != nil {
				diagnosticTransferFailure()
				continue
			}
			if len(canonical) > agentprotocol.MaxInlineDiagnosticResultBytes {
				if len(canonical) > agentprotocol.MaxHTTPSDiagnosticResultBytes || !c.queueDiagnosticUpload(ctx, diagnosticResult, canonical) {
					diagnosticTransferFailure()
				}
				continue
			}
			messageID, err := newMessageID()
			if err != nil {
				return err
			}
			message := agentprotocol.Envelope[agentprotocol.DiagnosticResult]{Kind: agentprotocol.KindDiagnosticResult,
				MessageID: messageID, SessionGeneration: diagnosticResult.generation, Payload: diagnosticResult.result}
			writeCtx, cancelWrite := context.WithTimeout(ctx, 5*time.Second)
			err = writeJSON(writeCtx, conn, message)
			cancelWrite()
			if err != nil {
				return err
			}
		case <-heartbeatTimer.C:
			if c.pending == nil {
				if err := c.prepareHeartbeat(); err != nil {
					return err
				}
			}
			if err := c.writeHeartbeat(ctx, conn); err != nil {
				return err
			}
			heartbeatTimer.Reset(interval)
		}
	}
}

func (c *client) prepareHeartbeat() error {
	nonce, err := newNonce()
	if err != nil {
		return err
	}
	progress, lastAttempt, lastSuccess, nextExpected := "not_started", (*time.Time)(nil), (*time.Time)(nil), (*time.Time)(nil)
	if c.collections != nil {
		progress, lastAttempt, lastSuccess, nextExpected = c.collections.Heartbeat()
	}
	heartbeat := agentprotocol.Heartbeat{RequestNonce: nonce, AppliedConfigurationRevision: c.revision,
		Scheduler: c.schedulerState(), CollectionProgress: progress, LastAttemptAt: lastAttempt,
		LastSuccessfulQueryAt: lastSuccess, NextExpectedExecutionAt: nextExpected, LeaseID: c.lease.LeaseID,
		RenewalSequence: fmt.Sprint(c.sequence)}
	c.pending = &heartbeat
	c.pendingSentAt = time.Time{}
	c.pendingServerAtSend = time.Time{}
	c.pendingLatestSentAt = time.Time{}
	return nil
}

func (c *client) writeHeartbeat(ctx context.Context, conn *websocket.Conn) error {
	ctx, span := telemetry.Tracer().Start(ctx, "agent.heartbeat.send")
	defer span.End()
	if c.pending == nil {
		return errors.New("heartbeat state is missing")
	}
	messageID, err := newMessageID()
	if err != nil {
		return err
	}
	message := agentprotocol.Envelope[agentprotocol.Heartbeat]{Kind: agentprotocol.KindHeartbeat, MessageID: messageID, SessionGeneration: c.generation, Payload: *c.pending}
	sentAt := time.Now()
	if c.pendingSentAt.IsZero() {
		c.pendingSentAt = sentAt
		c.pendingServerAtSend = c.serverTimeUpperBoundAt(sentAt)
	}
	c.pendingLatestSentAt = sentAt
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return writeJSON(writeCtx, conn, message)
}

func (c *client) handleMessage(ctx context.Context, conn *websocket.Conn, raw jsontext.Value) error {
	decoded, err := agentprotocol.DecodeMessage(raw)
	if err != nil {
		return err
	}
	switch message := decoded.(type) {
	case agentprotocol.Envelope[agentprotocol.HeartbeatAck]:
		if c.pending == nil || message.Payload.RequestNonce != c.pending.RequestNonce {
			return errors.New("heartbeat acknowledgement is invalid")
		}
		sequence, err := parseDecimal(message.Payload.RenewalSequence)
		pendingSequence, parseErr := parseDecimal(c.pending.RenewalSequence)
		lease := message.Payload.ExecutionLease
		leaseRevision, leaseErr := parseDecimal(lease.ConfigurationRevision)
		currentLeaseRevision, currentLeaseErr := parseDecimal(c.lease.ConfigurationRevision)
		currentAppliedRevision, appliedErr := parseDecimal(c.revision)
		if err != nil || parseErr != nil || leaseErr != nil || currentLeaseErr != nil || appliedErr != nil || sequence != pendingSequence+1 || message.SessionGeneration != c.generation || lease.AgentID != c.agentID || leaseRevision < currentLeaseRevision {
			return errors.New("heartbeat acknowledgement binding is invalid")
		}
		candidate := *c
		candidate.revision = lease.ConfigurationRevision
		if err := candidate.validateLease(lease, c.currentServerTime()); err != nil {
			return err
		}
		nowLocal := time.Now()
		deadline, deadlineErr := leaseDeadlineFromReplay(lease, c.pendingServerAtSend, c.pendingSentAt, c.pendingLatestSentAt, nowLocal)
		if deadlineErr != nil {
			return errors.New("renewed execution lease has no conservative remaining validity")
		}
		c.lease = message.Payload.ExecutionLease
		if c.lease.ConfigurationRevision == c.revision {
			c.leaseBaseline = nil
		}
		c.leaseDeadline = deadline
		if c.collections != nil {
			c.collections.SetLeaseAuthority(c.lease, deadline, c.clockSafe)
		}
		c.sequence = sequence
		c.pending = nil
		c.pendingSentAt = time.Time{}
		c.pendingServerAtSend = time.Time{}
		c.pendingLatestSentAt = time.Time{}
		if c.configurationPending || leaseRevision > currentAppliedRevision || revisionAfter(c.desiredRevision, lease.ConfigurationRevision) {
			if c.collections != nil && c.protocol != agentprotocol.ProtocolV2 {
				c.collections.SetPaused(true)
			}
			if err := c.reconcile(ctx, conn); err != nil {
				return err
			}
		}
		if c.desiredRevision != "" && !revisionAfter(c.desiredRevision, c.revision) {
			c.desiredRevision = ""
		}
	case agentprotocol.Envelope[agentprotocol.ConfigurationChanged]:
		if message.SessionGeneration != c.generation {
			return errors.New("configuration notice is invalid")
		}
		if revisionAfter(message.Payload.DesiredRevision, c.desiredRevision) {
			c.desiredRevision = message.Payload.DesiredRevision
		}
		c.configurationPending = true
		if c.collections != nil && c.protocol != agentprotocol.ProtocolV2 {
			c.collections.SetPaused(true)
		}
		if c.protocol == agentprotocol.ProtocolV2 && c.revision != "" {
			return c.reconcile(ctx, conn)
		}
	case agentprotocol.Envelope[agentprotocol.DiagnosticRequest]:
		if message.SessionGeneration != c.generation || c.diagnostics == nil {
			return errors.New("backend diagnostic request is invalid")
		}
		if err := c.diagnostics.start(ctx, message.Payload); err != nil {
			if errors.Is(err, errDiagnosticCapacity) {
				completed := diagnosticCapacityResult(message.Payload)
				completed.generation = c.generation
				c.diagnostics.offer(completed)
				return nil
			}
			return errors.New("backend diagnostic request was rejected")
		}
	case agentprotocol.Envelope[agentprotocol.DiagnosticCancel]:
		if message.SessionGeneration != c.generation || c.diagnostics == nil {
			return errors.New("backend diagnostic cancellation is invalid")
		}
		c.diagnostics.cancel(message.Payload.DiagnosticID)
	case agentprotocol.Envelope[agentprotocol.Shutdown]:

		return errReconnect
	case agentprotocol.Envelope[agentprotocol.Revoked]:

		return ErrRevoked
	default:
		return errors.New("backend sent unsupported message")
	}
	return nil
}

var errReconnect = errors.New("backend requested reconnect")
var ErrOwnerConflict = errors.New("agent credential has an active owner")
var ErrReplaced = errors.New("agent process was replaced")
var ErrRevoked = errors.New("agent credential revoked")
var ErrCredential = errors.New("agent credential rejected")
var ErrIncompatible = errors.New("backend protocol incompatible")
var ErrSessionRejected = errors.New("agent session was rejected; inspect the agent and credential")

func (c *client) schedulerState() string {
	if c.clockSafe {
		return "ready"
	}
	return "degraded"
}

func revisionAfter(revision, current string) bool {
	revisionValue, revisionErr := parseDecimal(revision)
	currentValue, currentErr := parseDecimal(current)
	return revisionErr == nil && currentErr == nil && revisionValue > currentValue
}

func closeAgentSession(conn *websocket.Conn) error {
	return conn.Close(websocket.StatusNormalClosure, "agent stopped")
}

func newNonce() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

func newMessageID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

func parseDecimal(value string) (int64, error) {
	var parsed int64
	if _, err := fmt.Sscan(value, &parsed); err != nil || fmt.Sprint(parsed) != value {
		return 0, errors.New("invalid decimal")
	}
	return parsed, nil
}

func writeJSON(ctx context.Context, conn *websocket.Conn, value agentprotocol.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := value.Validate(); err != nil {
		return err
	}
	if conn == nil {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil || len(data) > agentprotocol.MaxMessageBytes {
		return errors.New("protocol message unavailable")
	}
	return conn.Write(ctx, websocket.MessageText, data)
}

func readJSON[T any](ctx context.Context, conn *websocket.Conn, value *agentprotocol.Envelope[T]) error {
	var raw jsontext.Value
	if err := readRaw(ctx, conn, &raw); err != nil {
		return err
	}
	message, err := agentprotocol.DecodeMessage(raw)
	if err != nil {
		return err
	}
	typed, ok := message.(agentprotocol.Envelope[T])
	if !ok {
		return errors.New("unexpected backend message")
	}
	*value = typed
	return nil
}

func closeReasonError(reason string) error {
	switch reason {
	case "owner_replaced":
		return ErrReplaced
	case "active_owner":
		return ErrOwnerConflict
	case "credential_revoked":
		return ErrRevoked
	case "incompatible_protocol":
		return ErrIncompatible
	case "session_rejected":
		return ErrSessionRejected
	default:
		return nil
	}
}

func readRaw(ctx context.Context, conn *websocket.Conn, value *jsontext.Value) error {
	messageType, data, err := conn.Read(ctx)
	if closeError, ok := errors.AsType[websocket.CloseError](err); ok {
		if classified := closeReasonError(closeError.Reason); classified != nil {
			return classified
		}
	}
	if err != nil || messageType != websocket.MessageText {
		return errors.New("backend message unavailable")
	}
	*value = data
	return nil
}
