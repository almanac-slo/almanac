import { useEffect, useRef, useState } from 'react';
import type { AuthContext } from '../auth/client.ts';

export type AgentSafeDraft = { name: string; displayName: string; lifetime: string; nameEdited?: boolean };
export type AgentRecoveryCause = 'connection' | 'service' | 'timeout' | 'response';
export type AgentCreateIntent = { key: string; name: string; displayName: string; lifetimeSeconds?: number; retryAfterDeadline?: number; userID: string; outcome: 'unknown' | 'rejected' | 'conflict'; retryRejected?: 'session' | 'permission' | 'other'; recoveryCause?: AgentRecoveryCause; requestID?: string };
export type AgentLifecycleIntent = { kind: 'rotate' | 'revoke' | 'disable' | 'delete'; key: string; userID: string; agentID: string; credentialID?: string; etag: string; lifetimeSeconds?: number; overlapSeconds?: number; retryAfterDeadline?: number; outcome: 'unknown' | 'rejected' | 'conflict'; retryRejected?: 'session' | 'permission' | 'other' | 'conflict' };
export type SessionRecheck = { confirmed: true; context: AuthContext } | { confirmed: false };
const emptyAgentDraft: AgentSafeDraft = { name: '', displayName: '', lifetime: '' };

// Keep safe retry details across a session recheck, but never across identities.
export function useAgentRecovery(context: AuthContext | null) {
  const [agentDraft, setAgentDraft] = useState<AgentSafeDraft>(emptyAgentDraft);
  const [agentIntent, setAgentIntent] = useState<AgentCreateIntent | null>(null);
  const [agentLifecycleIntent, setAgentLifecycleIntent] = useState<AgentLifecycleIntent | null>(null);
  const identityRef = useRef<string | null>(null);
  useEffect(() => {
    const nextID = context?.session?.user_id ?? null;
    if (nextID !== null && identityRef.current !== null && nextID !== identityRef.current) {
      setAgentDraft(emptyAgentDraft);
      setAgentIntent(null);
    }
    if (nextID !== null) identityRef.current = nextID;
    if (agentIntent && nextID !== null && agentIntent.userID !== nextID) setAgentIntent(null);
    if (nextID !== null && agentLifecycleIntent && agentLifecycleIntent.userID !== nextID) setAgentLifecycleIntent(null);
  }, [context?.session?.user_id, context?.session?.restricted, context?.session?.role, agentIntent, agentLifecycleIntent]);

  function clearAgentRecovery() {
    setAgentDraft(emptyAgentDraft);
    setAgentIntent(null);
    setAgentLifecycleIntent(null);
  }

  return { agentDraft, setAgentDraft, agentIntent, setAgentIntent,
    agentLifecycleIntent, setAgentLifecycleIntent, clearAgentRecovery };
}
