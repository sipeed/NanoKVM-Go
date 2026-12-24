import { useAtomValue, useStore } from 'jotai';
import { useTranslation } from 'react-i18next';

import { stopTyping } from '@/api/hid';
import { feedback } from '@/lib/feedback.tsx';
import { isStoppingTypingAtom } from '@/jotai/keyboard.ts';

export function useStopTyping() {
  const { t } = useTranslation();
  const store = useStore();
  const isStopping = useAtomValue(isStoppingTypingAtom);

  // Returns whether the KVM accepted the request. A failure is shown only if it still matters.
  async function stop(id?: string, stillMatters = () => true) {
    try {
      const rsp = await stopTyping(id);
      if (rsp.code !== 0) throw new Error(rsp.msg);
      return true;
    } catch {
      if (stillMatters()) feedback.error(t('keyboard.errors.stopTyping'));
      return false;
    }
  }

  async function stopAll() {
    // A second request could arrive late and stop text that was started afterwards.
    if (store.get(isStoppingTypingAtom)) return;
    store.set(isStoppingTypingAtom, true);
    await stop();
    store.set(isStoppingTypingAtom, false);
  }

  return { isStopping, stop, stopAll };
}
