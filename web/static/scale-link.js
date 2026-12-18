// Browser adapter for the scale Link seam: Web Bluetooth + the Go WASM session.
//
// Web Bluetooth is plain JavaScript and cannot be called from Go WASM. This
// file owns the Bluetooth characteristics and the connection state machine:
//
// connecting -> ready -> live -> final
// any connected state -> lost on a dropped link or session error
//
// Notifications are forwarded to s400.notify(id, bytes); writes go from Go to
// writeFn(id, bytes) -> a Promise. Go still owns the protocol and crypto.

(function () {
    const SERVICE = 0xfe95;
    const REQUIRED = ['0010', '0019', '001b'];
    const OPTIONAL = ['0017', '001a', '001c'];

    const shortId = (uuid) => uuid.slice(4, 8);

    class ScaleLink {
        constructor({ onState, onReading, onLog }) {
            this.onState = onState || (() => { });
            this.onReading = onReading || (() => { });
            this.onLog = onLog || (() => { });
            this.device = null;
            this.chars = {};
            this.bound = [];
            this.running = false;
            this.closing = false;
            this.sessionEnded = null;
            this.onDisconnected = this.onDisconnected.bind(this);
        }

        static supported() {
            return typeof navigator !== 'undefined' && !!navigator.bluetooth;
        }

        static parseToken(text) {
            const hex = String(text || '').trim();
            if (!/^[0-9a-f]{24}$/i.test(hex)) {
                throw new Error('token must be 24 hex characters');
            }
            return Uint8Array.from(hex.match(/../g), (h) => parseInt(h, 16));
        }

        log(message) {
            this.onLog(message);
        }

        setState(state, detail) {
            this.onState(state, detail);
        }

        async init() {
            if (typeof Go === 'undefined') {
                throw new Error('wasm_exec.js is not loaded');
            }
            const go = new Go();
            let result;
            try {
                result = await WebAssembly.instantiateStreaming(fetch('/static/s400.wasm'), go.importObject);
            }
            catch (err) {
                // A missing application/wasm MIME type makes streaming instantiation reject.
                const buf = await (await fetch('/static/s400.wasm')).arrayBuffer();
                result = await WebAssembly.instantiate(buf, go.importObject);
            }
            // go.run() stays pending while the Go program lives, so do not await it.
            go.run(result.instance).then(
                () => {
                    this.running = false;
                    this.setState('lost', 'WASM stopped; reload the page');
                },
                (err) => {
                    this.running = false;
                    this.setState('lost', 'WASM crashed: ' + (err && err.message ? err.message : err));
                },
            );
            if (!globalThis.s400) {
                throw new Error('s400 was not registered by the Go program');
            }
            this.log('WASM ready');
        }

        async connect(tokenText) {
            const tokenBytes = ScaleLink.parseToken(tokenText);
            if (!ScaleLink.supported()) {
                throw new Error('Web Bluetooth is not available in this browser');
            }

            await this.closeSession();
            this.closing = false;

            try {
                this.setState('connecting', 'choosing device...');
                const options = {
                    filters: [{ namePrefix: 'Xiaomi' }],
                    optionalServices: [SERVICE],
                };
                this.device = await navigator.bluetooth.requestDevice(options);
                this.log(`device: ${this.device.name || '(no name)'}`);
                this.device.addEventListener('gattserverdisconnected', this.onDisconnected);

                this.setState('connecting', 'connecting GATT...');
                const server = await this.device.gatt.connect();
                const service = await server.getPrimaryService(SERVICE);
                const characteristics = await service.getCharacteristics();
                this.chars = {};
                for (const c of characteristics) this.chars[shortId(c.uuid)] = c;

                const missing = REQUIRED.filter((id) => !this.chars[id]);
                if (missing.length) throw new Error(`missing characteristics: ${missing.join(', ')}`);

                // Subscribe BEFORE starting the session: Go only sees what we forward.
                this.unbindNotifications();
                for (const id of [...REQUIRED, ...OPTIONAL]) {
                    const c = this.chars[id];
                    if (!c) continue;
                    try {
                        const handler = (event) => {
                            const value = event.target.value;
                            const bytes = new Uint8Array(value.buffer, value.byteOffset, value.byteLength);
                            if (globalThis.s400) globalThis.s400.notify(id, bytes); // Go copies it at once
                        };
                        c.addEventListener('characteristicvaluechanged', handler);
                        this.bound.push({ c, handler });
                        await c.startNotifications();
                    } catch (err) {
                        if (REQUIRED.includes(id)) throw new Error(`subscribe ${id}: ${err.message}`);
                        this.log(`skip subscribe ${id}: ${err.message}`);
                    }
                }
                await new Promise((resolve) => setTimeout(resolve, 300));

                let resolveEnded;
                this.sessionEnded = new Promise((resolve) => {
                    resolveEnded = resolve;
                });
                const endSession = () => {
                    this.running = false;
                    if (resolveEnded) resolveEnded();
                };

                const writeFn = async (id, data) => {
                    const c = this.chars[id];
                    if (!c) throw new Error(`no characteristic ${id}`);
                    if (c.writeValueWithoutResponse) await c.writeValueWithoutResponse(data);
                    else await c.writeValue(data);
                };

                const onEvent = (reading) => {
                    if (reading.type === 'live') {
                        this.setState('live');
                    } else if (reading.type === 'final') {
                        this.setState('final');
                    }
                    this.onReading(reading);
                };

                const onStatus = (status) => {
                    const text = String(status);
                    this.log(`status: ${text}`);
                    if (text === 'login ok') {
                        this.setState('ready');
                    } else if (text === 'stopped') {
                        endSession();
                        if (!this.closing) this.setState('lost', 'session stopped');
                    } else if (text.startsWith('error') || text.startsWith('panic')) {
                        endSession();
                        if (!this.closing) this.setState('lost', text);
                    }
                };

                this.setState('connecting', 'logging in...');
                const result = globalThis.s400.start(writeFn, tokenBytes, onEvent, onStatus);
                tokenBytes.fill(0); // Go copied the token inside start(); wipe our copy
                if (!(result === true || (result && result.ok === true))) {
                    endSession();
                    const detail = result && (result.error || result.status) ? result.error || result.status : JSON.stringify(result);
                    throw new Error('start refused: ' + detail);
                }
                this.running = true;
                this.log('logging in...');
            } catch (err) {
                await this.closeSession();
                this.setState('lost', err.message);
                throw err;
            }
        }

        async disconnect() {
            await this.closeSession();
            this.setState('idle');
        }

        async closeSession() {
            this.closing = true;
            // Wait for the Go session even if its status callback already fired
            // (an error or "stopped"): Go's deferred running=false runs just after
            // that callback, and a new start() before it is refused.
            if (globalThis.s400 && this.sessionEnded) {
                if (this.running) globalThis.s400.stop();
                await Promise.race([
                    this.sessionEnded,
                    new Promise((resolve) => setTimeout(resolve, 2000)),
                ]);
                await new Promise((resolve) => setTimeout(resolve, 0));
                this.sessionEnded = null;
            }
            this.running = false;
            this.unbindNotifications();
            if (this.device) {
                this.device.removeEventListener('gattserverdisconnected', this.onDisconnected);
                if (this.device.gatt && this.device.gatt.connected) {
                    this.device.gatt.disconnect();
                }
            }
            this.device = null;
            this.chars = {};
        }

        onDisconnected() {
            this.log('Bluetooth disconnected');
            if (globalThis.s400 && this.running) globalThis.s400.stop();
            this.running = false;
            this.unbindNotifications();
            this.device = null;
            this.chars = {};
            if (!this.closing) {
                this.setState('lost', 'Bluetooth disconnected');
            }
        }

        unbindNotifications() {
            for (const { c, handler } of this.bound) {
                c.removeEventListener('characteristicvaluechanged', handler);
            }
            this.bound = [];
        }
    }

    window.ScaleLink = ScaleLink;
})();
