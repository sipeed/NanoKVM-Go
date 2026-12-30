import type { NetBirdLogin, NetBirdStatus } from '@/api/extensions/netbird.ts';

import type { RemoteNetworkStatus } from '../../types.ts';

export const netbirdCloudUrl = 'https://api.netbird.io:443';

/**
 * An untouched server field sends nothing, so the device keeps its server even
 * if it could not be shown. A cleared field means NetBird Cloud.
 */
export function loginRequest(server: string | undefined, setupKey: string): NetBirdLogin {
  return {
    managementUrl: server === undefined ? '' : server.trim() || netbirdCloudUrl,
    setupKey: setupKey.trim()
  };
}

/** Access addresses in the order of preference: name, IPv6, IPv4. */
export function accessUrls(status: NetBirdStatus): string[] {
  if (!status.enabled || status.state !== 'connected') return [];
  return [status.nameUrl, status.ipv6Url, status.accessUrl].filter(Boolean);
}

export function isLoginAvailable(status: NetBirdStatus | undefined): boolean {
  return Boolean(status?.enabled && status.running);
}

export function toRemoteNetworkStatus(status: NetBirdStatus): RemoteNetworkStatus {
  if (status.busy || ['installing', 'authorizing', 'connecting'].includes(status.state))
    return 'busy';
  if (status.state === 'connected') return 'on';
  if (status.state === 'error' || status.state === 'offline' || status.error) return 'bad';
  return 'off';
}

export function errorMessageKey(code: string): string {
  const codes = [
    'installFailed',
    'loginFailed',
    'loginExpired',
    'keyLoginFailed',
    'invalidServer',
    'invalidSetupKey',
    'startRequired',
    'logoutFailed',
    'tunUnavailable',
    'apiUnavailable',
    'versionMismatch',
    'externalInstallation',
    'unsupportedArchitecture'
  ];
  return `netbird.${codes.includes(code) ? code : 'failed'}`;
}
