import assert from 'node:assert/strict';
import test from 'node:test';

import { getUnappliedCrop, readHevcDimensions } from '../src/pages/desktop/screen/hevc-dimensions.ts';

// libx265 SPS NALs. FFmpeg hevc_metadata set left/right/top/bottom to 6/10/4/12
// for 4:2:0, and 6/10/5/12 for 4:2:2.
const sps420 =
  '42010101600000030090000003000003003ca00a080c190ccf965654a4c2f016808000000300800000030084';
const spsFull =
  '42010101600000030090000003000003003fa00502016165959a4932bc05a02000000300200000030321';
const sps422 =
  '4201010408000003009d0800000300003cb00a080c190c61b96566924caf016808000003000800000300c840';
// Derived from sps420 with one sub-layer and both its profile and level flags set.
const spsSubLayer =
  '42010301600000030090000003000003003cc00001600000030090000003000003003ca00a080c190ccf965654a4c2f016808000000300800000030084';

const aud = '000001460110';
const pps = '000000014401c172b42240';
const coded = { codedWidth: 320, codedHeight: 192 };
const crop = { ...coded, x: 6, y: 4, width: 304, height: 176 };
const dimensions = (hex) => readHevcDimensions(Buffer.from(hex, 'hex'));

test('reads a real 4:2:0 SPS with EPBs and crop on all sides', () => {
  assert.deepEqual(dimensions(aud + '00000001' + sps420 + pps), crop);
  assert.deepEqual(dimensions(pps + '000001' + sps420 + aud), crop);
});

test('reads uncropped dimensions, sub-layer PTL, and 4:2:2 crop units', () => {
  assert.deepEqual(dimensions('00000001' + spsFull), {
    codedWidth: 640,
    codedHeight: 352,
    x: 0,
    y: 0,
    width: 640,
    height: 352
  });
  assert.deepEqual(dimensions('00000001' + spsSubLayer), crop);
  assert.deepEqual(dimensions('00000001' + sps422), { ...crop, y: 5, height: 175 });
});

test('rejects truncated geometry, invalid EPBs and TemporalId, and input without an SPS', () => {
  assert.equal(dimensions('00000001' + sps420.slice(0, 48)), undefined);
  assert.equal(dimensions('00000001' + sps420.replace('00000300', '00000304')), undefined);
  assert.equal(dimensions('000000014202' + sps420.slice(4)), undefined);
  assert.equal(dimensions(aud + pps), undefined);
});

const fullFrame = {
  ...coded,
  visibleRect: { x: 0, y: 0, width: 320, height: 192 },
  displayWidth: 320,
  displayHeight: 192
};

test('applies the crop only to a matching full, unscaled frame', () => {
  assert.deepEqual(getUnappliedCrop(fullFrame, crop), crop);
  assert.equal(getUnappliedCrop({ ...fullFrame, codedWidth: 328 }, crop), undefined);
  assert.equal(
    getUnappliedCrop({ ...fullFrame, displayWidth: 304, displayHeight: 176 }, crop),
    undefined
  );
});

test('does not crop an already cropped frame or a stream without a crop window', () => {
  const visibleRect = { x: 6, y: 4, width: 304, height: 176 };
  assert.equal(
    getUnappliedCrop({ ...fullFrame, visibleRect, displayWidth: 304, displayHeight: 176 }, crop),
    undefined
  );
  assert.equal(getUnappliedCrop({ ...fullFrame, visibleRect }, crop), undefined);
  assert.equal(getUnappliedCrop(fullFrame, { ...coded, ...fullFrame.visibleRect }), undefined);
  assert.equal(getUnappliedCrop(fullFrame), undefined);
});
