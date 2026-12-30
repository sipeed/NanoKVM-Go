import { http } from '@/lib/http.ts';

export type SyslogProtocol = 'udp' | 'tcp' | 'tls';

export type SyslogSettings = {
  enabled: boolean;
  host: string;
  port: number;
  protocol: SyslogProtocol;
};

export type SyslogStatus = SyslogSettings & {
  connected: boolean;
  sent: number;
  dropped: number;
  lastError: string;
};

// get log forwarding settings and counters
export function getSyslog() {
  return http.get('/api/vm/syslog');
}

// set log forwarding
export function setSyslog(settings: SyslogSettings) {
  return http.post('/api/vm/syslog', settings);
}
