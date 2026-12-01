import assert from 'node:assert/strict';
import test from 'node:test';

import { getSupportedVideoModes } from '../src/lib/video.ts';

test('HEVC RTP and Direct support are independent', (t) => {
  globalThis.window = { RTCPeerConnection() {}, VideoDecoder() {} };
  globalThis.RTCRtpReceiver = { getCapabilities: () => ({ codecs: [] }) };
  t.after(() => {
    delete globalThis.window;
    delete globalThis.RTCRtpReceiver;
  });

  assert.deepEqual(getSupportedVideoModes(true), ['h264-webrtc', 'h264-direct', 'h265-direct']);

  RTCRtpReceiver.getCapabilities = () => ({ codecs: [{ mimeType: 'video/H265' }] });
  assert.deepEqual(getSupportedVideoModes(false), ['h264-webrtc', 'h265-webrtc', 'h264-direct']);
});
