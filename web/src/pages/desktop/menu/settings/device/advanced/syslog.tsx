import { useCallback, useEffect, useState } from 'react';
import { Button, Input, InputNumber, Modal, Select, Switch } from 'antd';
import { useTranslation } from 'react-i18next';

import * as api from '@/api/syslog.ts';
import type { SyslogProtocol, SyslogSettings, SyslogStatus } from '@/api/syslog.ts';

const defaultPorts: Record<SyslogProtocol, number> = { udp: 514, tcp: 514, tls: 6514 };

const protocolOptions: { value: SyslogProtocol; label: string }[] = [
  { value: 'udp', label: 'UDP' },
  { value: 'tcp', label: 'TCP' },
  { value: 'tls', label: 'TLS' }
];

export const Syslog = () => {
  const { t } = useTranslation();

  const [status, setStatus] = useState<SyslogStatus | null>(null);
  const [draft, setDraft] = useState<SyslogSettings | null>(null);
  const [isModalOpen, setIsModalOpen] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState('');

  const load = useCallback(() => {
    return api
      .getSyslog()
      .then((rsp) => {
        if (rsp.code === 0) setStatus(rsp.data);
      })
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  // the connection state and the counters change while the dialog is open
  useEffect(() => {
    if (!isModalOpen) return;
    const timer = window.setInterval(load, 3000);
    return () => window.clearInterval(timer);
  }, [isModalOpen, load]);

  // fill the form once the settings are known
  useEffect(() => {
    if (!isModalOpen || draft || !status) return;
    const { enabled, host, port, protocol } = status;
    setDraft({ enabled, host, port, protocol });
  }, [isModalOpen, draft, status]);

  function openModal() {
    setDraft(null);
    setError('');
    setIsModalOpen(true);
    load();
  }

  function change(changes: Partial<SyslogSettings>) {
    setError('');
    setDraft((current) => current && { ...current, ...changes });
  }

  function changeProtocol(protocol: SyslogProtocol) {
    if (!draft) return;
    const usesDefaultPort = draft.port === defaultPorts[draft.protocol];
    change({ protocol, port: usesDefaultPort ? defaultPorts[protocol] : draft.port });
  }

  // right after saving there is neither a connection nor an error yet
  function connectionState({ connected, lastError }: SyslogStatus) {
    if (connected) return { color: 'text-green-500', text: t('settings.syslog.active') };
    if (lastError) return { color: 'text-red-500', text: t('settings.syslog.unreachable') };
    return { color: 'text-neutral-400', text: t('settings.syslog.connecting') };
  }

  const state = status?.enabled ? connectionState(status) : null;

  async function save() {
    if (!draft || isSaving) return;
    setIsSaving(true);
    setError('');

    try {
      const rsp = await api.setSyslog(draft);
      if (rsp.code !== 0) {
        setError(`${t('settings.syslog.saveFailed')}: ${rsp.msg}`);
        return;
      }
      setStatus(rsp.data);
    } catch (err) {
      console.log(err);
      setError(t('settings.syslog.saveFailed'));
    } finally {
      setIsSaving(false);
    }
  }

  const footer = [
    <Button key="cancel" disabled={isSaving} onClick={() => setIsModalOpen(false)}>
      {t('settings.syslog.close')}
    </Button>,
    <Button key="save" type="primary" loading={isSaving} disabled={!draft} onClick={save}>
      {t('settings.syslog.save')}
    </Button>
  ];

  return (
    <>
      <div className="flex items-center justify-between">
        <span>{t('settings.syslog.title')}</span>

        <Button type={status?.enabled ? 'primary' : 'default'} onClick={openModal}>
          {t('settings.syslog.configure')}
        </Button>
      </div>

      <Modal
        open={isModalOpen}
        closable={false}
        centered={true}
        footer={footer}
        onCancel={() => setIsModalOpen(false)}
      >
        <div className="flex flex-col space-y-3">
          <div className="flex flex-col rounded-lg bg-neutral-800 p-3">
            <span className="text-lg">{t('settings.syslog.title')}</span>
            <span className="text-xs text-neutral-500">{t('settings.syslog.hint')}</span>
          </div>

          <div className="flex justify-between rounded-lg bg-neutral-800 p-3">
            <span>{t('settings.syslog.enable')}</span>
            <Switch
              checked={!!draft?.enabled}
              disabled={!draft || isSaving}
              onChange={(enabled) => change({ enabled })}
            />
          </div>

          <label className="flex flex-col space-y-1">
            <span>{t('settings.syslog.server')}</span>
            <Input
              value={draft?.host ?? ''}
              placeholder={t('settings.syslog.serverPlaceholder')}
              disabled={!draft || isSaving}
              onChange={(e) => change({ host: e.target.value })}
            />
          </label>

          <div className="flex space-x-3">
            <label className="flex flex-1 flex-col space-y-1">
              <span>{t('settings.syslog.protocol')}</span>
              <Select
                value={draft?.protocol ?? 'udp'}
                options={protocolOptions}
                disabled={!draft || isSaving}
                onChange={changeProtocol}
              />
            </label>

            <label className="flex flex-1 flex-col space-y-1">
              <span>{t('settings.syslog.port')}</span>
              <InputNumber
                className="!w-full"
                min={1}
                max={65535}
                precision={0}
                value={draft?.port}
                disabled={!draft || isSaving}
                onChange={(port) => change({ port: port ?? 0 })}
              />
            </label>
          </div>

          {status && state && (
            <div className="flex flex-col space-y-1 text-sm">
              <span className={state.color}>{state.text}</span>
              {status.lastError && (
                <span className="break-all text-xs text-neutral-500">{status.lastError}</span>
              )}
              <span className="text-xs text-neutral-500">
                {t('settings.syslog.counters', { sent: status.sent, dropped: status.dropped })}
              </span>
            </div>
          )}

          {error && <span className="text-sm text-red-500">{error}</span>}
        </div>
      </Modal>
    </>
  );
};
