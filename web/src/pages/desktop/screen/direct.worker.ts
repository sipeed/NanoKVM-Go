import Queue from 'yocto-queue';

import {
  detectPortalEffectiveAreaFromImageData,
  getPortalContentSignature,
  PortalDetectionTracker
} from '../../../lib/portal-detection.ts';
import { getUnappliedCrop, readHevcDimensions, type HevcDimensions } from './hevc-dimensions.ts';

const PORTAL_DETECTION_INTERVAL_MS = 1000;
const PORTAL_DETECTION_SAMPLE_MAX = 520;
const h265Config = { codec: 'hev1.1.6.L93.B0', optimizeForLatency: true };

let canvas: OffscreenCanvas | null = null;
let ctx: OffscreenCanvasRenderingContext2D | null = null;
let rendering: boolean = false;
let frameTimer: ReturnType<typeof setTimeout> | undefined;
let decoder: VideoDecoder | null = null;
let config: { codec: string; optimizeForLatency: boolean } | null = null;
let hevcDimensions: HevcDimensions | undefined;
let lastScreenWidth = 0;
let lastScreenHeight = 0;
let lastPortalDetectionAt = 0;
let portalDetectionCanvas: OffscreenCanvas | null = null;
let portalDetectionEnabled = true;
const portalDetectionTracker = new PortalDetectionTracker();

const frameQueue = new Queue<VideoFrame>();

self.onmessage = (event: MessageEvent) => {
  const { type, data, canvas: offscreenCanvas, enabled } = event.data;

  switch (type) {
    case 'probe_h265':
      void probeH265Support();
      break;
    case 'init_h264':
    case 'init_h265':
      resetDecoder();
      hevcDimensions = undefined;
      canvas = offscreenCanvas;
      ctx = canvas!.getContext('2d') as OffscreenCanvasRenderingContext2D;
      setPortalDetectionEnabled(enabled !== false);
      config = type === 'init_h265' ? h265Config : { codec: 'avc1.42E01F', optimizeForLatency: true };
      break;
    case 'set_portal_detection':
      setPortalDetectionEnabled(enabled === true);
      break;
    case 'ws_message':
      handleWsMessage(data);
      break;
    case 'error':
    case 'close':
      resetDecoder();
      hevcDimensions = undefined;
      break;
  }
};

async function probeH265Support() {
  let supported = false;
  try {
    const result = await self.VideoDecoder?.isConfigSupported?.(h265Config);
    supported = result?.supported === true;
  } catch {
    // A rejected configuration is not usable for Direct mode.
  }
  self.postMessage({ type: 'h265_support', supported });
}

function handleWsMessage(message: ArrayBuffer) {
  try {
    if (message.byteLength < 9) {
      return;
    }

    const view = new DataView(message);
    const isKeyFrame = view.getUint8(0) === 1;
    const timestamp = Number(view.getBigUint64(1, true));
    const data = new Uint8Array(message, 9);

    if (isKeyFrame && config?.codec === h265Config.codec) {
      const next = readHevcDimensions(data);
      if (next && dimensionsChanged(hevcDimensions, next)) {
        // The key message that changes geometry must also start the new Annex B decoder.
        // It needs a single SPS, the required VPS/PPS, and a random-access picture.
        if (decoder) resetDecoder();
        hevcDimensions = next;
      }
    }

    if (!decoder && isKeyFrame) {
      initializeDecoder();
    }

    if (decoder?.state === 'configured') {
      decode(isKeyFrame, timestamp, data);
    }
  } catch (error) {
    console.error('Error processing WebSocket message in worker:', error);
  }
}

function dimensionsChanged(current: HevcDimensions | undefined, next: HevcDimensions) {
  return (
    !current ||
    current.codedWidth !== next.codedWidth ||
    current.codedHeight !== next.codedHeight ||
    current.x !== next.x ||
    current.y !== next.y ||
    current.width !== next.width ||
    current.height !== next.height
  );
}

function initializeDecoder() {
  if (!self.VideoDecoder) {
    console.log('Error: WebCodecs API not supported in this worker.');
    return;
  }

  if (!config) {
    return;
  }

  let instance: VideoDecoder;
  const init = {
    output: (frame: VideoFrame) => {
      if (decoder !== instance) {
        frame.close();
        return;
      }
      frameQueue.enqueue(frame);
      if (frameQueue.size >= 10) {
        frameQueue.dequeue()?.close();
      }

      if (!rendering) {
        rendering = true;
        processFrameQueue();
      }
    },
    error: () => {
      if (decoder === instance) resetDecoder();
    }
  };

  try {
    decoder = instance = new VideoDecoder(init);
    if (hevcDimensions) {
      const { codedWidth, codedHeight } = hevcDimensions;
      decoder.configure({ ...config, codedWidth, codedHeight });
    } else {
      decoder.configure(config);
    }
  } catch (err) {
    console.log(err);
    resetDecoder();
  }
}

function decode(isKeyFrame: boolean, timestamp: number, data: Uint8Array) {
  const chunk = new EncodedVideoChunk({
    type: isKeyFrame ? 'key' : 'delta',
    timestamp: timestamp,
    data: data
  });

  try {
    decoder?.decode(chunk);
  } catch (err: any) {
    if (err.name === 'TypeError' || err.message.includes('configured')) {
      resetDecoder();
    }
  }
}

function processFrameQueue() {
  const frame = frameQueue.dequeue();
  if (frame) {
    renderFrame(frame);
  }

  if (frameQueue.size > 0) {
    frameTimer = setTimeout(processFrameQueue, 0);
  } else {
    frameTimer = undefined;
    rendering = false;
  }
}

function renderFrame(frame: VideoFrame) {
  if (!canvas || !ctx) {
    frame.close();
    return;
  }

  const crop = getUnappliedCrop(frame, hevcDimensions);
  const width = crop?.width ?? frame.displayWidth;
  const height = crop?.height ?? frame.displayHeight;
  if (canvas.width !== width || canvas.height !== height) {
    canvas.width = width;
    canvas.height = height;
  }

  if (lastScreenWidth !== width || lastScreenHeight !== height) {
    lastScreenWidth = width;
    lastScreenHeight = height;
    self.postMessage({
      type: 'screen_size_changed',
      width,
      height,
      aspectRatio: width / height
    });
  }

  if (crop) {
    ctx.drawImage(frame, crop.x, crop.y, width, height, 0, 0, width, height);
  } else {
    ctx.drawImage(frame, 0, 0, width, height);
  }
  detectPortalAreaFromCanvas();
  frame.close();
}

function detectPortalAreaFromCanvas() {
  if (!portalDetectionEnabled || !canvas || !ctx || !canvas.width || !canvas.height) {
    return;
  }

  const now = Date.now();
  if (now - lastPortalDetectionAt < PORTAL_DETECTION_INTERVAL_MS) {
    return;
  }
  lastPortalDetectionAt = now;

  try {
    const scale = Math.min(1, PORTAL_DETECTION_SAMPLE_MAX / Math.max(canvas.width, canvas.height));
    const sampleWidth = Math.max(1, Math.round(canvas.width * scale));
    const sampleHeight = Math.max(1, Math.round(canvas.height * scale));

    portalDetectionCanvas ??= new OffscreenCanvas(sampleWidth, sampleHeight);
    if (
      portalDetectionCanvas.width !== sampleWidth ||
      portalDetectionCanvas.height !== sampleHeight
    ) {
      portalDetectionCanvas.width = sampleWidth;
      portalDetectionCanvas.height = sampleHeight;
    }

    const detectionCtx = portalDetectionCanvas.getContext('2d', { willReadFrequently: true });
    if (!detectionCtx) {
      return;
    }

    detectionCtx.drawImage(canvas, 0, 0, sampleWidth, sampleHeight);
    const imageData = detectionCtx.getImageData(0, 0, sampleWidth, sampleHeight);
    const detected = detectPortalEffectiveAreaFromImageData(imageData, sampleWidth, sampleHeight);
    const contentSignature = getPortalContentSignature(imageData, detected);
    const tracked = portalDetectionTracker.update(
      {
        ...detected,
        sourceWidth: canvas.width,
        sourceHeight: canvas.height,
        contentRect: detected.contentRect
          ? {
              left: Math.round(detected.contentRect.left / scale),
              top: Math.round(detected.contentRect.top / scale),
              width: Math.round(detected.contentRect.width / scale),
              height: Math.round(detected.contentRect.height / scale)
            }
          : null,
        contentAspectRatio: detected.contentRect
          ? detected.contentRect.width / detected.contentRect.height
          : canvas.width / canvas.height
      },
      contentSignature
    );

    self.postMessage({
      type: 'portal_effective_area',
      area: tracked.area,
      phase: tracked.phase
    });
  } catch (err) {
    console.log(err);
  }
}

function setPortalDetectionEnabled(enabled: boolean) {
  if (portalDetectionEnabled === enabled) {
    return;
  }

  portalDetectionEnabled = enabled;
  lastPortalDetectionAt = 0;
  portalDetectionTracker.reset();
  if (!enabled) {
    portalDetectionCanvas = null;
  }
}

function resetDecoder() {
  clearTimeout(frameTimer);
  frameTimer = undefined;
  if (decoder && decoder.state !== 'closed') {
    try {
      decoder.close();
    } catch (err) {
      console.log(err);
    }
  }

  decoder = null;
  rendering = false;
  lastScreenWidth = 0;
  lastScreenHeight = 0;
  lastPortalDetectionAt = 0;
  portalDetectionTracker.reset();

  for (const frame of frameQueue.drain()) frame.close();
}
