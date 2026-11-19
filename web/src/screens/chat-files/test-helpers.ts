export function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
export function mediaDoubles() {
  const restores: (() => void)[] = [];
  const replace = (target: object, name: string, value: unknown) => {
    const previous = Object.getOwnPropertyDescriptor(target, name);
    Object.defineProperty(target, name, { configurable: true, writable: true, value });
    restores.push(() => {
      if (previous) Object.defineProperty(target, name, previous);
      else Reflect.deleteProperty(target, name);
    });
  };
  const state = {
    width: 400, height: 200, blobBytes: 4, nullBlob: false, nullContext: false, failDecode: false,
    reads: [] as number[][], closed: 0, draws: [] as { width: number; height: number }[],
    beforeDecode: async () => {},
  };
  replace(globalThis, 'createImageBitmap', async (blob: Blob) => {
    await state.beforeDecode();
    if (state.failDecode) throw new Error('decode failed');
    state.reads.push([...new Uint8Array(await blob.arrayBuffer())]);
    return { width: state.width, height: state.height, close: () => { state.closed++; } } as ImageBitmap;
  });
  replace(HTMLCanvasElement.prototype, 'getContext', function(this: HTMLCanvasElement) {
    if (state.nullContext) return null;
    return { drawImage: () => state.draws.push({ width: this.width, height: this.height }) };
  });
  replace(HTMLCanvasElement.prototype, 'toBlob', (callback: BlobCallback, mime: string) => {
    callback(state.nullBlob ? null : new Blob([new Uint8Array(state.blobBytes)], { type: mime }));
  });
  return { state, restore: () => restores.reverse().forEach(restore => restore()) };
}
export function touchMedia(touch: boolean) {
  const previous = window.matchMedia;
  window.matchMedia = query => ({
    matches: touch && query === '(hover: none), (pointer: coarse)', media: query, onchange: null,
    addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false,
  });
  return () => { window.matchMedia = previous; };
}
