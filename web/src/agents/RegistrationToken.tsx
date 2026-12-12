import { useState, type RefObject } from 'react';
import { Button } from '../components/ui/index.ts';

export function RegistrationToken({ token, tokenClose, closeToken }: {
  token: string;
  tokenClose: RefObject<HTMLButtonElement | null>;
  closeToken: () => void;
}) {
  const [copyNotice, setCopyNotice] = useState('');

  async function copyToken() {
    try {
      await navigator.clipboard.writeText(token);
      setCopyNotice('Token copied.');
    } catch {
      setCopyNotice('Copy was unavailable. Select and copy the token manually.');
    }
  }

  return <div className="agents-token">
    <p>This token is shown once. Copy it now and store it securely.</p>
    <label htmlFor="issued-agent-token">Agent token</label>
    <output id="issued-agent-token" aria-label="Agent token" className="agents-token-value">{token}</output>
    <Button onClick={() => void copyToken()}>Copy token</Button>
    {copyNotice && <p role="status">{copyNotice}</p>}
    <Button ref={tokenClose} variant="outline" onClick={closeToken}>Close token</Button>
  </div>;
}
