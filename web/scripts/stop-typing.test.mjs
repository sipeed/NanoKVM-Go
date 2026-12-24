import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import vm from 'node:vm';
import ts from 'typescript';

const keyboardMenu = path.resolve(import.meta.dirname, '../src/pages/desktop/menu/keyboard');

function transpile(fileName) {
  return ts.transpileModule(fs.readFileSync(fileName, 'utf8'), {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      jsx: ts.JsxEmit.ReactJSX,
      esModuleInterop: true
    },
    fileName: path.basename(fileName)
  }).outputText;
}

// Renders a component with stub hooks; find() returns the props of a rendered element.
// Components mounted with the same store share their atoms, as they do in the page.
function mount(file, name, api, store = new Map()) {
  const state = [];
  const errors = [];
  let hook = 0;
  const jsx = (type, props) => ({ type, props });
  const load = (fileName) => {
    const exports = {};
    const require = (id) => {
      if (id === './use-stop-typing.ts') return load('use-stop-typing.ts');
      if (!(id in modules)) throw new Error(`unexpected module: ${id}`);
      return modules[id];
    };
    vm.runInNewContext(transpile(path.join(keyboardMenu, fileName)), {
      exports,
      require,
      console: { log() {} }
    });
    return exports;
  };
  const modules = {
    react: {
      useRef: (initial) => (state[hook++] ??= { current: initial }),
      useState: (initial) => {
        const index = hook++;
        if (!(index in state)) state[index] = initial;
        return [state[index], (value) => (state[index] = value)];
      }
    },
    'react/jsx-runtime': { jsx, jsxs: jsx, Fragment: 'fragment' },
    'react-i18next': { useTranslation: () => ({ t: (key) => key }) },
    antd: { Button: 'button', Input: { TextArea: 'textarea' }, Modal: 'modal' },
    clsx: { __esModule: true, default: () => '' },
    jotai: {
      useAtomValue: (atom) => store.get(atom) ?? false,
      useSetAtom: () => () => {},
      useStore: () => store
    },
    'lucide-react': { CircleStopIcon: 'icon', ClipboardIcon: 'icon' },
    '@/api/hid': api,
    '@/components/ui/button-base.tsx': { ButtonBase: 'button' },
    '@/lib/feedback.tsx': { feedback: { error: (text) => errors.push(text) } },
    '@/jotai/keyboard.ts': { isStoppingTypingAtom: 'isStopping' }
  };
  const component = load(file)[name];

  function find(match) {
    hook = 0;
    const visit = (node) => {
      if (Array.isArray(node)) return node.map(visit).find(Boolean);
      if (!node?.props) return undefined;
      return match(node) ? node.props : visit(node.props.children);
    };
    return visit(component());
  }
  return {
    errors,
    find,
    withText: (text) => find((node) => [node.props.children].flat().includes(text)),
    settle: () => new Promise((resolve) => setImmediate(resolve))
  };
}

test('stopping a paste from its dialog keeps the text and shows no error', async () => {
  let finishPaste;
  const dialog = mount('paste.tsx', 'Paste', {
    paste: () => new Promise((resolve) => (finishPaste = resolve)),
    stopTyping: async () => ({ code: 0 })
  });
  const textArea = () => dialog.find((node) => node.type === 'textarea');
  let focused = 0;
  textArea().ref.current = { focus: () => focused++ };

  textArea().onChange({ target: { value: 'hello' } });
  assert.equal(dialog.withText('keyboard.stopTyping'), undefined, 'nothing to stop yet');
  dialog.withText('keyboard.submit').onClick();
  dialog.withText('keyboard.stopTyping').onClick();
  await dialog.settle();
  assert.equal(dialog.withText('keyboard.stopTyping').loading, true, 'the paste has not ended yet');

  finishPaste({ code: -4 });
  await dialog.settle();
  assert.equal(textArea().value, 'hello');
  assert.equal(dialog.withText('keyboard.errors.paste'), undefined);
  assert.ok(dialog.withText('keyboard.typingStopped'));
  assert.equal(focused, 1);
  let kept = 0;
  const press = (repeat) =>
    textArea().onKeyDown({ key: 'Enter', repeat, preventDefault: () => kept++ });
  press(true);
  assert.equal(kept, 1, 'an Enter still held on the Stop button does not change the text');
  press(false);
  press(true);
  assert.equal(kept, 1, 'a new press repeats as usual');
  assert.equal(dialog.withText('keyboard.stopTyping'), undefined);
  assert.equal(dialog.withText('keyboard.submit').disabled, false);
  assert.deepEqual(dialog.errors, []);

  textArea().onChange({ target: { value: 'other' } });
  assert.equal(
    dialog.withText('keyboard.typingStopped'),
    undefined,
    'the note is about the old text'
  );
});

test('the dialog stops only its own paste', async () => {
  const pastes = [];
  const stops = [];
  const dialog = mount('paste.tsx', 'Paste', {
    paste: async (_, id) => (pastes.push(id), { code: -4 }),
    stopTyping: async (id) => (stops.push(id), { code: 0 })
  });
  dialog.find((node) => node.type === 'textarea').onChange({ target: { value: 'hello' } });
  for (let n = 0; n < 2; n++) {
    dialog.withText('keyboard.submit').onClick();
    assert.equal(dialog.find((node) => node.type === 'textarea').readOnly, true);
    assert.equal(dialog.withText('keyboard.typingStopped'), undefined);
    dialog.withText('keyboard.stopTyping').onClick();
    assert.equal(dialog.withText('keyboard.stopTyping').loading, true);
    await dialog.settle();
  }
  assert.deepEqual(stops, pastes);
  assert.ok(pastes[0] && pastes[1] && pastes[0] !== pastes[1], 'each paste has its own id');
});

test('the dialog lets the user try again after a failed stop', async () => {
  let stops = 0;
  const dialog = mount('paste.tsx', 'Paste', {
    paste: () => new Promise(() => {}),
    stopTyping: async () => (stops++, { code: -1 })
  });
  dialog.find((node) => node.type === 'textarea').onChange({ target: { value: 'hello' } });
  dialog.withText('keyboard.submit').onClick();
  dialog.withText('keyboard.stopTyping').onClick();
  await dialog.settle();
  assert.equal(stops, 1);
  assert.equal(dialog.withText('keyboard.stopTyping').loading, false);
  assert.deepEqual(dialog.errors, ['keyboard.errors.stopTyping']);
});

test('a stop that fails after its paste has ended does not affect the next paste', async () => {
  const pastes = [];
  const stops = [];
  const dialog = mount('paste.tsx', 'Paste', {
    paste: () => new Promise((resolve) => pastes.push(resolve)),
    stopTyping: () => new Promise((resolve) => stops.push(resolve))
  });
  dialog.find((node) => node.type === 'textarea').onChange({ target: { value: 'hello' } });
  for (let n = 0; n < 2; n++) {
    dialog.withText('keyboard.submit').onClick();
    dialog.withText('keyboard.stopTyping').onClick();
    if (n === 0) pastes[0]({ code: -4 });
    await dialog.settle();
  }
  stops[0]({ code: -1 });
  await dialog.settle();
  assert.equal(dialog.withText('keyboard.stopTyping').loading, true);
  assert.deepEqual(dialog.errors, []);
});

test('the keyboard menu stops typing and reports each failure', async () => {
  const replies = [
    async () => ({ code: 0 }),
    async () => ({ code: -1 }),
    async () => Promise.reject(new Error('offline'))
  ];
  const menu = mount('stop-typing.tsx', 'StopTyping', { stopTyping: () => replies.shift()() });
  const failures = [];
  while (replies.length) {
    menu.find((node) => node.type === 'button').onClick({ detail: 0 });
    await menu.settle();
    failures.push(menu.errors.length);
  }
  assert.deepEqual(failures, [0, 1, 2]);
});

test('a stop from the menu also blocks a new paste until it is done', async () => {
  let finishStop;
  let pastes = 0;
  let stops = 0;
  const api = {
    paste: () => (pastes++, Promise.resolve({ code: 0 })),
    stopTyping: () => (stops++, new Promise((resolve) => (finishStop = resolve)))
  };
  const store = new Map();
  const menu = mount('stop-typing.tsx', 'StopTyping', api, store);
  const dialog = mount('paste.tsx', 'Paste', api, store);
  dialog.find((node) => node.type === 'textarea').onChange({ target: { value: 'hello' } });

  const stopAll = menu.find((node) => node.type === 'button').onClick;
  stopAll({ detail: 0 });
  stopAll({ detail: 0 }); // before the page renders again
  assert.equal(stops, 1, 'only one request at a time');
  dialog.withText('keyboard.submit').onClick();
  assert.equal(pastes, 0);

  finishStop({ code: 0 });
  await menu.settle();
  dialog.withText('keyboard.submit').onClick();
  assert.equal(pastes, 1);
});

test('Enter and Space press the menu button once and do not go to the host', () => {
  let stops = 0;
  const api = { stopTyping: () => (stops++, new Promise(() => {})) };
  for (const key of ['Enter', ' ']) {
    const menu = mount('stop-typing.tsx', 'StopTyping', api);
    stops = 0;
    for (const repeat of [false, true, true]) {
      const button = menu.find((node) => node.type === 'button');
      const calls = [];
      button.onKeyDown({
        key,
        repeat,
        preventDefault: () => calls.push('preventDefault'),
        stopPropagation: () => calls.push('stopPropagation')
      });
      assert.deepEqual(calls, ['preventDefault', 'stopPropagation']);
      assert.equal(button.onKeyUp, undefined, 'the page must see the release of a key it sent');
    }
    assert.equal(stops, 1);
    const pressed = menu.find((node) => node.type === 'button');
    assert.equal(pressed['aria-disabled'], true);
    assert.equal(pressed.disabled, undefined, 'a disabled button loses the focus');
  }
});

test('other keys, shortcuts, and all keys after a pointer click, go to the host', () => {
  const menu = mount('stop-typing.tsx', 'StopTyping', { stopTyping: async () => ({ code: 0 }) });
  const button = menu.find((node) => node.type === 'button');
  button.onKeyDown({ key: 'a' });
  button.onKeyDown({ key: ' ', ctrlKey: true });
  let blurred = 0;
  button.onClick({ detail: 1, currentTarget: { blur: () => blurred++ } });
  assert.equal(blurred, 1);
});

test('the page sends no repeats, and a release only for a key whose press it sent', () => {
  const listeners = {};
  const sent = [];
  const noop = () => {};
  const document = { addEventListener: (name, listener) => (listeners[name] = listener) };
  const keyboard = { keyDown: (code) => code, keyUp: (code) => `${code} up`, reset: noop };
  const special = { handleKeyDown: () => false, handleKeyUp: () => false };
  // The page uses these; any other import only has to exist.
  const known = {
    react: { useEffect: (run) => run(), useRef: (current) => ({ current }) },
    jotai: { useAtomValue: (atom) => atom === 'enabled' },
    '@/jotai/onboarding.ts': { keyboardInputEnabledAtom: 'enabled' }
  };
  const anyImport = new Proxy(
    {},
    {
      get: (_, name) => {
        if (name === 'KeyboardReport')
          return function () {
            return keyboard;
          };
        if (name === 'normalizeKeyCode') return (_os, event) => event.code;
        if (name === 'inputRouter') return { sendKeyboard: (_source, code) => sent.push(code) };
        if (name === 'InputSource') return {};
        return () => special;
      }
    }
  );
  const exports = {};
  vm.runInNewContext(transpile(path.resolve(keyboardMenu, '../../keyboard/index.tsx')), {
    exports,
    require: (id) => known[id] ?? anyImport,
    document,
    window: { addEventListener: noop },
    HTMLElement: class {}
  });
  exports.Keyboard();

  const event = { code: 'Enter', repeat: false, preventDefault: noop, stopPropagation: noop };
  // The Stop typing button kept the first press.
  listeners.keydown({ ...event, repeat: true });
  listeners.keyup(event);
  assert.deepEqual(sent, []);

  listeners.keydown(event);
  listeners.keydown({ ...event, repeat: true });
  listeners.keyup(event);
  assert.deepEqual(sent, ['Enter', 'Enter up']);
});
