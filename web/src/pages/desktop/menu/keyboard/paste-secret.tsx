import { ChangeEvent, ClipboardEvent, DragEvent, useRef, useState } from 'react';
import { Button, Input, Modal, type InputRef } from 'antd';
import clsx from 'clsx';
import { useSetAtom } from 'jotai';
import { KeyRoundIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { paste } from '@/api/hid';
import { isKeyboardEnableAtom } from '@/jotai/keyboard.ts';

import { checkSecret, isMultiline } from './secret-text.ts';

export const PasteSecret = () => {
  const { t } = useTranslation();
  const setIsKeyboardEnable = useSetAtom(isKeyboardEnableAtom);

  const [isModalOpen, setIsModalOpen] = useState(false);
  const [secret, setSecret] = useState('');
  const [isLoading, setIsLoading] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  const inputRef = useRef<InputRef>(null);
  const check = checkSecret(secret);
  const invalidMsg =
    check === 'tooLong'
      ? t('keyboard.pasteSecret.tooLong')
      : check === 'unsupported'
        ? t('keyboard.tips')
        : '';
  const message = errMsg || invalidMsg;

  function onChange(e: ChangeEvent<HTMLInputElement>) {
    setSecret(e.target.value);
    setErrMsg('');
  }

  // A password input silently joins lines, which would corrupt a multi-line key.
  function refuseMultiline(
    e: ClipboardEvent<HTMLInputElement> | DragEvent<HTMLInputElement>,
    data: DataTransfer
  ) {
    if (!isMultiline(data.getData('text'))) return;
    e.preventDefault();
    // Masked text left behind could be sent by mistake.
    setSecret('');
    setErrMsg(t('keyboard.pasteSecret.singleLine'));
  }

  function close() {
    if (isLoading) return;
    setSecret('');
    setErrMsg('');
    setIsModalOpen(false);
  }

  function submit() {
    if (isLoading || check !== 'ok') return;
    setIsLoading(true);
    setErrMsg('');

    // Never log the error here: a failed request carries the secret in its body.
    paste(secret)
      .then((rsp) => {
        if (rsp.code !== 0) {
          setErrMsg(t('keyboard.errors.paste'));
          return;
        }

        setIsModalOpen(false);
      })
      .catch(() => {
        setErrMsg(t('keyboard.errors.paste'));
      })
      .finally(() => {
        setSecret('');
        setIsLoading(false);
      });
  }

  function afterOpenChange(open: boolean) {
    if (open) {
      inputRef.current?.focus();
    }

    setIsKeyboardEnable(!open);
  }

  return (
    <>
      <div
        className={clsx(
          'flex cursor-pointer select-none items-center space-x-2 rounded py-1 pl-2 pr-5 hover:bg-neutral-700/70'
        )}
        onClick={() => setIsModalOpen(true)}
      >
        <KeyRoundIcon size={18} />
        <span>{t('keyboard.pasteSecret.title')}</span>
      </div>

      <Modal
        open={isModalOpen}
        centered={false}
        title={t('keyboard.pasteSecret.title')}
        footer={null}
        destroyOnHidden
        onCancel={close}
        afterOpenChange={afterOpenChange}
      >
        <div className="pb-3 text-xs text-neutral-500">{t('keyboard.pasteSecret.tips')}</div>

        <Input.Password
          ref={inputRef}
          value={secret}
          status={message ? 'error' : ''}
          visibilityToggle={false}
          autoComplete="new-password"
          aria-label={t('keyboard.pasteSecret.title')}
          disabled={isLoading}
          onChange={onChange}
          onPaste={(e) => refuseMultiline(e, e.clipboardData)}
          onDrop={(e) => refuseMultiline(e, e.dataTransfer)}
          onPressEnter={submit}
        />

        {message && (
          <div role="alert" className="pt-1 text-sm text-red-500">
            {message}
          </div>
        )}

        <div className="flex justify-center py-3">
          <Button type="primary" loading={isLoading} disabled={check !== 'ok'} onClick={submit}>
            {t('keyboard.submit')}
          </Button>
        </div>
      </Modal>
    </>
  );
};
