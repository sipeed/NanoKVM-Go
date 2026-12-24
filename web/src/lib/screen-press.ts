// Call this where a press on the remote screen is cancelled with preventDefault().
// Cancelling also stops the browser from moving focus and from sending the mousedown
// that closes popovers, so the toolbar would keep taking keys meant for the host.
export function handleScreenPress() {
  const focused = document.activeElement;
  if (focused instanceof HTMLElement && focused !== document.body) focused.blur();
  document.body.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
}
