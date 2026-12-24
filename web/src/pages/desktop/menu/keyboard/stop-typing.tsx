import type { KeyboardEvent, MouseEvent } from 'react';
import { CircleStopIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { ButtonBase } from '@/components/ui/button-base.tsx';

import { useStopTyping } from './use-stop-typing.ts';

export const StopTyping = () => {
  const { t } = useTranslation();
  const { isStopping, stopAll } = useStopTyping();

  function onClick(event: MouseEvent<HTMLButtonElement>) {
    // After a pointer click, let the next keys go to the host.
    if (event.detail > 0) event.currentTarget.blur();
    stopAll();
  }

  // The page sends keys to the host. Keep the ones that press this button. It
  // sends the release only if it sent the press.
  function onKeyDown(event: KeyboardEvent) {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    if (event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) return;
    event.preventDefault();
    event.stopPropagation();
    if (!event.repeat) stopAll();
  }

  return (
    <ButtonBase
      className="flex w-full items-center space-x-2 rounded border-0 bg-transparent py-1 pl-2 pr-5 text-left text-neutral-300 hover:bg-neutral-700/70 aria-disabled:opacity-50"
      // disabled would drop the focus, and a held Enter would go to the host.
      aria-disabled={isStopping}
      onClick={onClick}
      onKeyDown={onKeyDown}
    >
      <CircleStopIcon className="shrink-0" size={18} />
      <span>{t('keyboard.stopTyping')}</span>
    </ButtonBase>
  );
};
