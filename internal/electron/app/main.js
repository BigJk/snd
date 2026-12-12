'use strict';

// Electron main process for Sales & Dungeons.
//
// Started by the Go launcher (package electron). It connects back to the Go side
// over a local TCP socket (127.0.0.1) and exchanges newline-delimited JSON messages:
//
//   Go -> Electron: {"type":"openWindow","url":"...","width":800,"height":600}
//                   {"type":"focus"}
//                   {"type":"quit"}
//   Electron -> Go: {"type":"hello","token":"..."}  (first message, authenticates the connection)
//                   {"type":"ready"}                (main window created)
//                   {"type":"error","message":"..."}

const { app, BrowserWindow } = require('electron');
const net = require('net');
const readline = require('readline');

const config = JSON.parse(process.env.SND_ELECTRON_CONFIG || '{}');
const port = Number(process.env.SND_ELECTRON_PORT);
const token = process.env.SND_ELECTRON_TOKEN;

// Don't leak the launcher secrets to renderer processes (they get nodeIntegration).
delete process.env.SND_ELECTRON_CONFIG;
delete process.env.SND_ELECTRON_PORT;
delete process.env.SND_ELECTRON_TOKEN;

if (config.appName) {
	app.setName(config.appName);
}

for (const sw of config.switches || []) {
	const [name, value] = sw.replace(/^-+/, '').split(/=(.*)/s);
	app.commandLine.appendSwitch(name, value);
}

const remoteMain = require('@electron/remote/main');
remoteMain.initialize();

let mainWindow = null;
let socket = null;
const send = (msg) => socket?.write(JSON.stringify(msg) + '\n');

if (!port || !token) {
	console.error('missing SND_ELECTRON_PORT / SND_ELECTRON_TOKEN, this script must be started by Sales & Dungeons');
	app.exit(1);
} else if (!app.requestSingleInstanceLock()) {
	app.exit(0);
} else {
	start();
}

function focusMainWindow() {
	if (!mainWindow) {
		return;
	}
	if (mainWindow.isMinimized()) {
		mainWindow.restore();
	}
	mainWindow.show();
	mainWindow.focus();
}

function openWindow(msg) {
	const win = new BrowserWindow({
		width: msg.width || 800,
		height: msg.height || 600,
		center: true,
		icon: config.icon || undefined,
	});
	win.loadURL(msg.url).catch((err) => send({ type: 'error', message: `loading window failed: ${err.message}` }));
}

function createMainWindow() {
	const main = config.mainWindow || {};

	mainWindow = new BrowserWindow({
		width: main.width || 1600,
		height: main.height || 920,
		center: true,
		icon: config.icon || undefined,
		webPreferences: {
			// The frontend uses require('electron'), @electron/remote and <webview> for the print preview.
			nodeIntegration: true,
			contextIsolation: false,
			sandbox: false,
			webviewTag: true,
		},
	});
	remoteMain.enable(mainWindow.webContents);
	mainWindow.on('closed', () => (mainWindow = null));

	// The backend might still be starting up, so retry a few times.
	let attempts = 0;
	const load = () => mainWindow?.loadURL(main.url).catch(() => {});
	mainWindow.webContents.on('did-fail-load', (_event, _code, _desc, _url, isMainFrame) => {
		if (isMainFrame && attempts++ < 20) {
			setTimeout(load, 500);
		}
	});
	load();

	if (config.devTools) {
		mainWindow.webContents.openDevTools();
	}
}

function start() {
	socket = net.connect({ host: '127.0.0.1', port });

	socket.on('error', (err) => {
		console.error('launcher connection error:', err.message);
		app.quit();
	});

	// If the Go side goes away there is nothing left to show.
	socket.on('close', () => app.quit());

	socket.on('connect', () => {
		send({ type: 'hello', token });

		readline.createInterface({ input: socket }).on('line', (line) => {
			let msg;
			try {
				msg = JSON.parse(line);
			} catch (err) {
				send({ type: 'error', message: `invalid message: ${err.message}` });
				return;
			}

			switch (msg.type) {
				case 'openWindow':
					openWindow(msg);
					break;
				case 'focus':
					focusMainWindow();
					break;
				case 'quit':
					app.quit();
					break;
				default:
					send({ type: 'error', message: `unknown message type: ${msg.type}` });
			}
		});
	});

	app.on('second-instance', focusMainWindow);

	app.whenReady().then(() => {
		createMainWindow();
		send({ type: 'ready' });
	});
}
