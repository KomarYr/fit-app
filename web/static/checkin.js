// Page behavior for /checkin: DOM updates, the Save button, and the JSON POST.
// The scale adapter in scale-link.js owns Bluetooth and connection state.

(function () {
    const $ = (id) => document.getElementById(id);
    const logEl = $('log');
    const statusEl = $('status');
    const tokenEl = $('token');
    const connectBtn = $('connect');
    const disconnectBtn = $('disconnect');
    const saveBtn = $('save');
    const savedEl = $('saved');

    let link = null;
    let wasmReady = false;
    let state = 'idle';
    let finalReading = null;
    let saving = false;
    let saved = false;

    function log(message) {
        const t = new Date().toISOString().slice(11, 23);
        logEl.textContent += `${t} ${message}\n`;
        logEl.scrollTop = logEl.scrollHeight;
    }

    function setStatus(text) {
        statusEl.textContent = text;
    }

    function connectedState() {
        return state === 'connecting' || state === 'ready' || state === 'live' || state === 'final';
    }

    function updateButtons() {
        connectBtn.disabled = !wasmReady || state === 'connecting';
        disconnectBtn.disabled = !connectedState();
        saveBtn.disabled = state !== 'final' || !finalReading || saving || saved;
    }

    function onState(next, detail) {
        state = next;
        switch (next) {
            case 'idle':
                setStatus('idle: paste the scale token and connect');
                break;
            case 'connecting':
                setStatus(detail || 'connecting to the scale...');
                break;
            case 'ready':
                setStatus('connected - step on the scale');
                break;
            case 'live':
                setStatus('measuring...');
                break;
            case 'final':
                setStatus('final reading received - press Save');
                break;
            case 'lost':
                setStatus(`connection lost${detail ? `: ${detail}` : ''} - reconnect`);
                break;
        }
        updateButtons();
    }

    function onReading(reading) {
        if (reading.type === 'live') {
            $('weight').innerHTML = `${reading.weightKg.toFixed(1)}<small> kg</small>`;
            $('stable').textContent = reading.stable ? 'stable' : 'measuring...';
        } else if (reading.type === 'final') {
            finalReading = reading;
            saved = false;
            savedEl.hidden = true;
            $('weight').innerHTML = `${reading.weightKg.toFixed(1)}<small> kg</small>`;
            $('stable').textContent = reading.stable ? 'stable' : 'not stable';
            const when = reading.timestamp ? new Date(reading.timestamp * 1000).toLocaleString() : 'unknown';
            $('final').textContent =
                `weight: ${reading.weightKg.toFixed(1)} kg\n` +
                `impedance: ${reading.impOhm.toFixed(1)} ohm (low: ${reading.impLowOhm.toFixed(1)})\n` +
                `profile: ${reading.profileID}\n` +
                `time: ${when}`;
            updateButtons();
        }
    }

    async function connect() {
        try {
            await link.connect(tokenEl.value);
        } catch (err) {
            log(`connect failed: ${err.message}`);
            if (state !== 'lost') {
                setStatus(`connect failed: ${err.message}`);
                updateButtons();
            }
        }
    }

    async function save() {
        if (!finalReading || saving) return;
        saving = true;
        savedEl.hidden = true;
        updateButtons();

        const payload = {
            taken_at: new Date(finalReading.timestamp * 1000).toISOString(),
            weight_kg: finalReading.weightKg,
            impedance_ohm: finalReading.impOhm,
            impedance_low_ohm: finalReading.impLowOhm,
            scale_profile_id: finalReading.profileID,
        };

        try {
            const response = await fetch('/snapshots', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(payload),
            });
            if (!response.ok) {
                const text = (await response.text()).trim();
                throw new Error(text || `HTTP ${response.status}`);
            }
            const created = await response.json();
            saved = true;
            savedEl.textContent = `Saved snapshot #${created.id}`;
            savedEl.hidden = false;
            log(`saved snapshot #${created.id}`);
        } catch (err) {
            log(`save failed: ${err.message}`);
            setStatus(`save failed: ${err.message}`);
        } finally {
            saving = false;
            updateButtons();
        }
    }

    async function init() {
        if (!ScaleLink.supported()) {
            $('unsupported').hidden = false;
            setStatus('no Web Bluetooth');
            return;
        }
        link = new ScaleLink({ onState, onReading, onLog: log });
        try {
            await link.init();
            wasmReady = true;
            onState('idle');
        } catch (err) {
            log(`WASM load failed: ${err.message}`);
            setStatus(`WASM failed: ${err.message}`);
        }
        updateButtons();
    }

    connectBtn.addEventListener('click', connect);
    disconnectBtn.addEventListener('click', () => link.disconnect());
    saveBtn.addEventListener('click', save);
    updateButtons();
    init();
})();
