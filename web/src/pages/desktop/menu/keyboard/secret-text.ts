export type SecretCheck = 'ok' | 'empty' | 'tooLong' | 'unsupported';

// The server refuses longer text.
const maxSecretLength = 1024;

// The device can only type printable ASCII. It skips anything else, which would
// send a wrong secret with no visible sign, so refuse it up front.
export function checkSecret(value: string): SecretCheck {
  if (!value) return 'empty';
  if (value.length > maxSecretLength) return 'tooLong';
  return /^[\x20-\x7e]+$/.test(value) ? 'ok' : 'unsupported';
}

// A line break at the very end is common when copying and is safe to drop.
export function isMultiline(value: string): boolean {
  return /[\r\n]/.test(value.replace(/[\r\n]+$/, ''));
}
