export function isWebrtcSupported() {
  // WebRTC-blocking extensions often keep the property but set it to undefined, so check constructibility instead of property presence.
  return typeof window !== 'undefined' && typeof window.RTCPeerConnection === 'function';
}

export function isWebrtcMode(mode: string | null): mode is 'h264-webrtc' | 'h265-webrtc' {
  return mode === 'h264-webrtc' || mode === 'h265-webrtc';
}

export function isDecoderSupported() {
  return 'VideoDecoder' in window;
}

export function isH265Supported() {
  if (typeof RTCRtpReceiver === 'undefined' || typeof RTCRtpReceiver.getCapabilities !== 'function') {
    return false;
  }

  const capabilities = RTCRtpReceiver.getCapabilities('video');
  const h265Codec = capabilities?.codecs?.find(
    (codec) => codec.mimeType.toLowerCase() === 'video/h265'
  );

  return !!h265Codec;
}

export function probeH265DirectSupport() {
  if (
    typeof Worker !== 'function' ||
    typeof HTMLCanvasElement === 'undefined' ||
    typeof HTMLCanvasElement.prototype.transferControlToOffscreen !== 'function'
  ) {
    return Promise.resolve(false);
  }

  return new Promise<boolean>((resolve) => {
    let worker: Worker | undefined;
    const finish = (supported: boolean) => {
      clearTimeout(timeout);
      worker?.terminate();
      resolve(supported);
    };
    const timeout = setTimeout(() => finish(false), 2000);

    try {
      worker = new Worker(new URL('../pages/desktop/screen/direct.worker.ts', import.meta.url), {
        type: 'module'
      });
      worker.onmessage = ({ data }) => {
        if (data?.type === 'h265_support') finish(data.supported === true);
      };
      worker.onerror = worker.onmessageerror = () => finish(false);
      worker.postMessage({ type: 'probe_h265' });
    } catch {
      finish(false);
    }
  });
}

export function getSupportedVideoModes(h265DirectSupported = false) {
  const videoModes: string[] = [];

  if (isWebrtcSupported()) {
    videoModes.push('h264-webrtc');

    if (isH265Supported()) {
      videoModes.push('h265-webrtc');
    }
  }

  if (isDecoderSupported()) {
    videoModes.push('h264-direct');
  }

  if (h265DirectSupported) videoModes.push('h265-direct');

  return videoModes;
}
