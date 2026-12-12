import type { AgentCreateIntent, AgentRecoveryCause } from './useAgentRecovery.ts';

export const AGENT_NAME = /^[a-z][a-z0-9-]{0,62}$/;
export const agentNameError = 'Use 1–63 lowercase letters, numbers, or hyphens, starting with a letter.';
export function suggestAgentName(displayName: string) {
  const slug = displayName.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
  if (!slug) return '';
  const identifier = /^[a-z]/.test(slug) ? slug : `agent-${slug}`;
  return identifier.slice(0, 63).replace(/-+$/g, '');
}
export function recoveryCause(code: string): AgentRecoveryCause {
  if (code === 'management_unavailable') return 'service';
  if (code === 'request_timeout') return 'timeout';
  if (code === 'connection_failed' || code === 'request_cancelled') return 'connection';
  return 'response';
}
export function registrationFeedback(intent: AgentCreateIntent, conflicted: boolean, proofRejected: 'session' | 'unavailable' | false, rateLimited: boolean) {
  if (conflicted || intent.outcome === 'conflict') return { heading: 'Registration needs reconciliation', message: 'The server reported a conflict. Reconcile the agent and credential history before starting another request.' };
  if (proofRejected === 'session') return { heading: 'Session needs checking', message: intent.outcome === 'unknown' ? 'This retry was rejected because the session was not accepted. An earlier attempt remains unconfirmed. Check the session and refresh agent records before a deliberate retry.' : 'The request was rejected because the session was not accepted. Check the session before a deliberate retry.' };
  if (proofRejected === 'unavailable') return { heading: 'Session status unavailable', message: 'The request was rejected, but the current session could not be confirmed. Check the session before retrying.' };
  if (rateLimited) return { heading: 'Registration is rate limited', message: intent.outcome === 'unknown' ? 'This retry was rate limited. The earlier result remains unconfirmed. Wait, refresh agent records, then retry deliberately with the same request.' : 'The server rejected this request temporarily. Wait before retrying.' };
  if (intent.retryRejected === 'session') return { heading: 'Registration not confirmed', message: 'The last retry was rejected because the session was not accepted. An earlier result remains unconfirmed. Check the session, refresh agent records, then retry with this same request.' };
  if (intent.retryRejected === 'permission') return { heading: 'Registration not confirmed', message: 'The last retry was rejected for lack of permission. An earlier result remains unconfirmed; confirm administrator authority before retrying this request.' };
  if (intent.retryRejected === 'other') return { heading: 'Registration not confirmed', message: 'The last retry was rejected. An earlier result remains unconfirmed; refresh agent records and keep using this same request while reconciling it.' };
  if (intent.recoveryCause === 'service') return { heading: 'Registration not confirmed', message: 'Agent management reported that it is temporarily unavailable. Registration may still have completed. Refresh agent records or wait for service to recover; a deliberate retry reuses this same request and will not create a duplicate.' };
  if (intent.recoveryCause === 'connection') return { heading: 'Registration not confirmed', message: 'No response was received from Almanac. Registration may still have completed. Check your connection and refresh agent records before deciding; a deliberate retry reuses this same request and will not create a duplicate.' };
  if (intent.recoveryCause === 'timeout') return { heading: 'Registration not confirmed', message: 'The registration request timed out before a response arrived. It may still have completed. Refresh agent records before deciding; a deliberate retry reuses this same request and will not create a duplicate.' };
  if (intent.recoveryCause === 'response') return { heading: 'Registration not confirmed', message: 'Almanac returned a response that could not be verified. Registration may still have completed. Refresh agent records before deciding; a deliberate retry reuses this same request and will not create a duplicate.' };
  if (intent.outcome === 'rejected') return { heading: 'Registration was not accepted', message: 'The server rejected this request before confirming registration. Review the request and retry deliberately with the same request key.' };
  return { heading: 'Registration not confirmed', message: 'Registration may have completed. Refresh agent records before deciding. A deliberate retry reuses this same request key; a replay cannot return the one-time token.' };
}
