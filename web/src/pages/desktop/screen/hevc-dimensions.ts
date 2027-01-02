export type HevcDimensions = {
  codedWidth: number;
  codedHeight: number;
  x: number;
  y: number;
  width: number;
  height: number;
};

function startCode(data: Uint8Array, index: number) {
  if (data[index] !== 0 || data[index + 1] !== 0) return 0;
  if (data[index + 2] === 1) return 3;
  return data[index + 2] === 0 && data[index + 3] === 1 ? 4 : 0;
}

// Read only the geometry prefix (dimensions and conformance window) of an Annex B SPS.
export function readHevcDimensions(data: Uint8Array): HevcDimensions | undefined {
  let start = -1;
  for (let i = 0; i + 4 < data.length; i++) {
    const prefix = startCode(data, i);
    const header = i + prefix;
    // Type 33, base layer, TemporalId 0.
    if (prefix && data[header] === 0x42 && data[header + 1] === 1) {
      start = header + 2;
      break;
    }
  }
  if (start < 0) return;

  let end = start;
  while (end < data.length && !startCode(data, end)) {
    if (++end - start > 65536) return;
  }
  const rbsp = new Uint8Array(end - start);
  let length = 0;
  let zeros = 0;
  for (let i = start; i < end; i++) {
    const value = data[i];
    if (zeros === 2 && value === 3) {
      if (i + 1 === end || data[i + 1] > 3) return;
      zeros = 0;
    } else {
      rbsp[length++] = value;
      zeros = value === 0 ? Math.min(zeros + 1, 2) : 0;
    }
  }

  let bit = 0;
  function skip(bits: number) {
    if (bit + bits > length * 8) throw new Error('Truncated HEVC SPS');
    bit += bits;
  }
  function read(bits: number) {
    const start = bit;
    skip(bits);
    let value = 0;
    for (let i = start; i < bit; i++) {
      value = value * 2 + ((rbsp[i >> 3] >> (7 - (i & 7))) & 1);
    }
    return value;
  }
  function ue() {
    let leading = 0;
    while (read(1) === 0) {
      if (++leading > 30) throw new Error('Invalid HEVC SPS value');
    }
    return 2 ** leading - 1 + read(leading);
  }

  try {
    skip(4); // VPS ID
    const layers = read(3);
    if (layers > 6) return;
    skip(1); // temporal ID nesting
    skip(96); // general profile (88 bits) and level (8 bits)
    const profiles = Array.from({ length: layers }, () => read(2));
    if (layers) skip((8 - layers) * 2); // reserved bits
    for (const flags of profiles) {
      if (flags & 2) skip(88);
      if (flags & 1) skip(8);
    }
    if (ue() > 15) return; // SPS ID
    const chroma = ue();
    if (chroma > 3) return;
    if (chroma === 3) skip(1); // separate_colour_plane_flag; crop units are 1x1 either way
    const codedWidth = ue();
    const codedHeight = ue();
    // Product bounds, not HEVC limits: at most 8192 per axis and 33,554,432 coded pixels.
    if (codedWidth > 8192 || codedHeight > 8192 || codedWidth * codedHeight > 33_554_432) return;
    let x = 0;
    let y = 0;
    let width = codedWidth;
    let height = codedHeight;
    if (read(1)) {
      const subWidth = chroma === 1 || chroma === 2 ? 2 : 1;
      const subHeight = chroma === 1 ? 2 : 1;
      x = ue() * subWidth;
      width -= x + ue() * subWidth;
      y = ue() * subHeight;
      height -= y + ue() * subHeight;
    }
    if (width > 0 && height > 0) return { codedWidth, codedHeight, x, y, width, height };
  } catch {
    // Unreadable geometry leaves the existing decoder configuration untouched.
  }
}

// Apply the conformance window only if the decoder exposed the entire unscaled surface.
export function getUnappliedCrop(
  frame: Pick<VideoFrame, 'codedWidth' | 'codedHeight' | 'visibleRect' | 'displayWidth' | 'displayHeight'>,
  dimensions?: HevcDimensions
) {
  if (!dimensions) return;
  const { codedWidth, codedHeight, width, height } = dimensions;
  if (width === codedWidth && height === codedHeight) return;

  const rect = frame.visibleRect;
  if (
    rect?.x === 0 &&
    rect.y === 0 &&
    rect.width === codedWidth &&
    rect.height === codedHeight &&
    frame.codedWidth === codedWidth &&
    frame.codedHeight === codedHeight &&
    frame.displayWidth === codedWidth &&
    frame.displayHeight === codedHeight
  )
    return dimensions;
}
