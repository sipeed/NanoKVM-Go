import { ChangeEvent, KeyboardEvent, useRef, useState } from 'react';
import { Button, Input, Modal, type InputRef } from 'antd';
import clsx from 'clsx';
import { useSetAtom } from 'jotai';
import { ClipboardIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { paste } from '@/api/hid';
import { isKeyboardEnableAtom } from '@/jotai/keyboard.ts';

import { useStopTyping } from './use-stop-typing.ts';

const { TextArea } = Input;

const PASTE_STOPPED = -4;

export const Paste = () => {
  const { t } = useTranslation();
  const setIsKeyboardEnable = useSetAtom(isKeyboardEnableAtom);

  const [isModalOpen, setIsModalOpen] = useState(false);
  const [inputValue, setInputValue] = useState('');
  const [status, setStatus] = useState<'' | 'error'>('');
  const [isLoading, setIsLoading] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [isStoppingPaste, setIsStoppingPaste] = useState(false);
  const [isStopped, setIsStopped] = useState(false);

  const { isStopping, stop } = useStopTyping();

  const inputRef = useRef<InputRef>(null);
  const pasteId = useRef('');
  const ignoreRepeats = useRef(false);
  const hasInvalidInput = status === 'error';

  function onChange(e: ChangeEvent<HTMLTextAreaElement>) {
    const value = e.target.value;
    setStatus(isASCII(value) ? '' : 'error');
    setInputValue(value);
    setIsStopped(false);
  }

  // After a stop the focus moves here. An Enter that is still held on the Stop
  // button must not change the text.
  function onKeyDown(e: KeyboardEvent) {
    if (!e.repeat) ignoreRepeats.current = false;
    if (ignoreRepeats.current) e.preventDefault();
  }

  function submit() {
    if (isLoading || isStopping || !isASCII(inputValue)) return;
    setIsLoading(true);
    setErrMsg('');
    setIsStopped(false);
    // Stop only this paste, not text from another browser or an agent.
    pasteId.current = `${Date.now()}-${Math.random()}`;

    paste(inputValue, pasteId.current)
      .then((rsp) => {
        // Keep the text, so the user can see what was being sent.
        if (rsp.code === PASTE_STOPPED) {
          setIsStopped(true);
          ignoreRepeats.current = true;
          inputRef.current?.focus();
          return;
        }

        if (rsp.code !== 0) {
          console.log(rsp.msg);
          setErrMsg(t('keyboard.errors.paste'));
          return;
        }

        setInputValue('');
        setStatus('');
        setErrMsg('');
        setIsModalOpen(false);
      })
      .catch((err) => {
        console.log(err);
        setErrMsg(t('keyboard.errors.paste'));
      })
      .finally(() => {
        pasteId.current = '';
        setIsLoading(false);
        setIsStoppingPaste(false);
      });
  }

  async function stopPaste() {
    const id = pasteId.current;
    if (!id) return; // the paste has just ended
    const isActive = () => pasteId.current === id;
    setIsStoppingPaste(true);
    // Once it is accepted, wait for the paste to end.
    if (!(await stop(id, isActive)) && isActive()) setIsStoppingPaste(false);
  }

  function afterOpenChange(open: boolean) {
    if (open) {
      inputRef.current?.focus();
    }

    setIsKeyboardEnable(!open);
  }

  function isASCII(value: string) {
    for (let i = 0; i < value.length; i++) {
      if (value.charCodeAt(i) > 127) {
        return false;
      }
    }
    return true;
  }

  return (
    <>
      <div
        className={clsx(
          'flex cursor-pointer select-none items-center space-x-2 rounded py-1 pl-2 pr-5 hover:bg-neutral-700/70'
        )}
        onClick={() => setIsModalOpen(true)}
      >
        <ClipboardIcon size={18} />
        <span>{t('keyboard.paste')}</span>
      </div>

      <Modal
        open={isModalOpen}
        centered={false}
        title={t('keyboard.paste')}
        footer={null}
        onCancel={() => setIsModalOpen(false)}
        afterOpenChange={afterOpenChange}
      >
        <div
          className={clsx('pb-3 text-xs', hasInvalidInput ? 'text-red-500' : 'text-neutral-500')}
        >
          {t('keyboard.tips')}
        </div>

        <TextArea
          ref={inputRef}
          value={inputValue}
          status={status}
          showCount
          maxLength={1024}
          autoSize={{ minRows: 5, maxRows: 12 }}
          placeholder={t('keyboard.placeholder')}
          onChange={onChange}
          onKeyDown={onKeyDown}
          readOnly={isLoading}
        />

        {errMsg && <div className="pt-1 text-sm text-red-500">{errMsg}</div>}

        {isStopped && (
          <div className="pt-1 text-sm text-neutral-400">{t('keyboard.typingStopped')}</div>
        )}

        <div className="flex justify-center space-x-3 py-3">
          <Button
            type="primary"
            loading={isLoading}
            disabled={hasInvalidInput || isStopping}
            htmlType="submit"
            onClick={submit}
          >
            {t('keyboard.submit')}
          </Button>
          {isLoading && (
            <Button danger loading={isStoppingPaste} onClick={stopPaste}>
              {t('keyboard.stopTyping')}
            </Button>
          )}
        </div>
      </Modal>
    </>
  );
};
