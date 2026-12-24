import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import vm from 'node:vm';
import ts from 'typescript';

const src = path.resolve(import.meta.dirname, '../src');

class FakeElement {
  style = {};
  listeners = new Map();
  addEventListener(type, listener) {
    this.listeners.set(type, listener);
  }
  removeEventListener() {}
}

function load(file, modules, globals) {
  const filename = path.join(src, file);
  const output = ts.transpileModule(fs.readFileSync(filename, 'utf8'), {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX
    }
  }).outputText;
  const exports = {};
  const require = (id) => {
    if (!(id in modules)) throw new Error(`unexpected module: ${id}`);
    return modules[id];
  };
  vm.runInNewContext(output, { exports, require, ...globals }, { filename });
  return exports;
}

test('a screen press removes focus and sends the mousedown that closes popovers', () => {
  const sent = [];
  const body = new FakeElement();
  body.dispatchEvent = (event) => sent.push([event.type, event.bubbles]);
  const button = new FakeElement();
  let blurred = 0;
  button.blur = () => blurred++;
  const document = { body, activeElement: button };
  class MouseEvent extends Event {}
  const { handleScreenPress } = load(
    'lib/screen-press.ts',
    {},
    { document, MouseEvent, HTMLElement: FakeElement }
  );

  handleScreenPress();
  assert.equal(blurred, 1);
  assert.deepEqual(sent, [['mousedown', true]]);

  document.activeElement = body; // has no blur(): calling it would throw
  handleScreenPress();
  assert.equal(sent.length, 2);
});

// Runs the component's effects against a fake input region.
function mountPointerCapture(mouseMode) {
  const region = new FakeElement();
  const seen = { presses: 0, published: 0 };
  const { PointerEventsCap } = load(
    'pages/desktop/mouse/pointer-events-cap.tsx',
    {
      react: { useEffect: (effect) => effect(), useState: (initial) => [initial(), () => {}] },
      jotai: { useAtomValue: (atom) => atom },
      '@/lib/input-region.ts': {
        getInputRegionElement: () => region,
        subscribeInputRegion: () => () => {}
      },
      '@/lib/input-router.ts': { InputSource: {} },
      '@/lib/screen-press.ts': { handleScreenPress: () => seen.presses++ },
      '@/jotai/mouse.ts': { mouseModeAtom: mouseMode },
      '@/jotai/preview.ts': { isPreviewModeAtom: false },
      './pointer-events-cap.ts': {
        publishPointerEvent: () => seen.published++,
        recordBrowserInputCapture: () => ({ sequence: 1, capturedAt: 0 })
      }
    },
    { window: new FakeElement(), HTMLElement: FakeElement }
  );
  PointerEventsCap();
  const dispatch = (type, pointerType) =>
    region.listeners.get(type)({
      type,
      pointerId: 1,
      pointerType,
      preventDefault() {},
      stopPropagation() {}
    });
  return { seen, dispatch };
}

test('pressing the remote screen counts as a screen press, moving over it does not', () => {
  const { seen, dispatch } = mountPointerCapture('absolute');
  dispatch('pointermove', 'mouse');
  assert.equal(seen.presses, 0);
  dispatch('pointerdown', 'mouse');
  dispatch('pointerup', 'mouse');
  assert.equal(seen.presses, 1);
});

test('a native touch is a screen press but is not published as a pointer event', () => {
  const { seen, dispatch } = mountPointerCapture('touch-screen');
  dispatch('pointerdown', 'touch');
  assert.deepEqual(seen, { presses: 1, published: 0 });
});

test('a left press on the black area is a screen press, other buttons are left to the browser', () => {
  const jsx = (type, props) => ({ type, props });
  const element = {
    style: {},
    getBoundingClientRect: () => ({ left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0 }),
    querySelector: () => null,
    setPointerCapture() {}
  };
  let presses = 0;
  const { ScreenViewport } = load('pages/desktop/screen/screen-viewport.tsx', {
    react: {
      useEffect() {},
      useLayoutEffect() {},
      useRef: (initial) => ({ current: initial ?? element })
    },
    'react/jsx-runtime': { jsx, jsxs: jsx },
    jotai: { useAtom: () => [{ x: 0, y: 0 }, () => {}] },
    '@/lib/screen-press.ts': { handleScreenPress: () => presses++ },
    '@/jotai/screen.ts': {},
    '@/hooks/useResponsiveDevice.ts': { useResponsiveDevice: () => ({ isMobileDevice: false }) }
  });
  const content = ScreenViewport({ contentStyle: {}, screenScale: 1 });
  const { onPointerDown } = content.type(content.props).props;

  let cancelled = 0;
  const press = (button) =>
    onPointerDown({
      pointerType: 'mouse',
      pointerId: 1,
      button,
      preventDefault: () => cancelled++
    });
  press(2);
  assert.deepEqual([presses, cancelled], [0, 0]);
  press(0);
  assert.deepEqual([presses, cancelled], [1, 1]);
});
