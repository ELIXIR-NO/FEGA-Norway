// Renders the hand-drawn bifrost sketches to static SVG in src/assets/sketches/.
// Rerun after editing a drawing:
//
//   npm ci --prefix scripts/sketches && node scripts/sketches/render.mjs
//
// The output is generated: edit this file, never the .svg files. rough.js
// wobble is seeded, so a sketch redraws identically as long as its seed and the
// order of its elements stay the same.

import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseHTML } from 'linkedom';
import roughModule from 'roughjs';

const rough = roughModule.default ?? roughModule;
const OUT = join(dirname(fileURLToPath(import.meta.url)), '../../src/assets/sketches');

const NS = 'http://www.w3.org/2000/svg';
const INK = '#1e1e1e';
const SOFT = '#868e96';
const SOFT_TEXT = '#6b6f76';
const GO = '#1971c2';
const MONO = "'JetBrains Mono Variable', 'JetBrains Mono', ui-monospace, monospace";

// Text styles, applied in class order so a later class overrides an earlier one.
const STYLES = {
	name: { size: 27, weight: 700 },
	sub: { size: 20, fill: SOFT_TEXT },
	lbl: { size: 20, fill: SOFT_TEXT },
	go: { fill: GO, weight: 700 },
	zone: { size: 22, fill: SOFT_TEXT, weight: 700 },
	h: { size: 34, weight: 700 },
	b: { size: 27 },
	s: { size: 22, fill: SOFT_TEXT },
	c: { size: 22 },
	mono: { size: 19, mono: true },
	big: { size: 21 },
	ok: { fill: '#2b8a3e', weight: 700 },
	bad: { fill: '#c92a2a', weight: 700 },
};

const { document } = parseHTML('<!doctype html><html><body></body></html>');

let svg;
let rc;
let seed;
let texts;

const o = (extra) =>
	Object.assign({ stroke: INK, strokeWidth: 1.8, roughness: 1.3, bowing: 1.2, seed: seed++ }, extra || {});
const add = (n) => svg.appendChild(n);

function text(x, y, s, cls, anchor) {
	const style = {};
	for (const c of cls.split(' ')) Object.assign(style, STYLES[c]);
	const t = document.createElementNS(NS, 'text');
	t.setAttribute('x', x);
	t.setAttribute('y', y);
	t.setAttribute('text-anchor', anchor || 'middle');
	t.setAttribute('font-size', style.size);
	if (style.weight) t.setAttribute('font-weight', style.weight);
	if (style.fill) t.setAttribute('fill', style.fill);
	if (style.mono) t.setAttribute('font-family', MONO);
	t.textContent = s;
	add(t);
	texts.push({ x, y, s, anchor: anchor || 'middle', ...style });
}
function box(x, y, w, h, fill, extra) {
	add(rc.rectangle(x, y, w, h, o(Object.assign({ fill, fillStyle: 'solid' }, extra || {}))));
}
function arrow(pts, color) {
	// The deploy path is drawn heavier than the supporting calls.
	const strokeWidth = color === GO ? 2.6 : 1.8;
	add(rc.linearPath(pts, o({ stroke: color, strokeWidth, roughness: 1 })));
	const [x1, y1] = pts[pts.length - 2];
	const [x2, y2] = pts[pts.length - 1];
	const a = Math.atan2(y2 - y1, x2 - x1);
	const L = 15;
	for (const d of [-0.45, 0.45]) {
		add(
			rc.line(
				x2,
				y2,
				x2 - L * Math.cos(a + d),
				y2 - L * Math.sin(a + d),
				o({ stroke: color, strokeWidth, roughness: 0.8 }),
			),
		);
	}
}
function dot(x, y, fill) {
	add(rc.circle(x, y, 16, o({ fill, fillStyle: 'solid' })));
}

// Icons, each drawn around a centre point.
const icon = {
	laptop(x, y) {
		add(rc.rectangle(x - 34, y - 28, 68, 44, o({ fill: '#a5d8ff', fillStyle: 'solid' })));
		add(rc.polygon([[x - 46, y + 28], [x + 46, y + 28], [x + 36, y + 16], [x - 36, y + 16]], o({ fill: '#dee2e6', fillStyle: 'solid' })));
	},
	key(x, y) {
		add(rc.circle(x - 14, y, 20, o({ fill: '#ffec99', fillStyle: 'solid' })));
		add(rc.line(x - 4, y, x + 24, y, o()));
		add(rc.line(x + 14, y, x + 14, y + 9, o()));
		add(rc.line(x + 22, y, x + 22, y + 9, o()));
	},
	file(x, y) {
		add(rc.polygon([[x - 15, y - 20], [x + 6, y - 20], [x + 15, y - 11], [x + 15, y + 20], [x - 15, y + 20]], o({ fill: '#ffffff', fillStyle: 'solid' })));
		for (const dy of [-4, 4, 12]) add(rc.line(x - 8, y + dy, x + 8, y + dy, o({ strokeWidth: 1.2, stroke: SOFT })));
	},
	branch(x, y) {
		add(rc.line(x - 14, y - 16, x - 14, y + 16, o()));
		add(rc.path(`M ${x - 14} ${y + 4} C ${x - 14} ${y - 8}, ${x + 14} ${y - 2}, ${x + 14} ${y - 14}`, o()));
		for (const [cx, cy] of [[x - 14, y - 20], [x - 14, y + 20], [x + 14, y - 18]]) add(rc.circle(cx, cy, 12, o({ fill: '#b2f2bb', fillStyle: 'solid' })));
	},
	lock(x, y) {
		add(rc.arc(x, y - 6, 30, 34, Math.PI, 2 * Math.PI, false, o({ strokeWidth: 2.4 })));
		add(rc.rectangle(x - 21, y - 6, 42, 32, o({ fill: '#ffec99', fillStyle: 'solid' })));
		add(rc.circle(x, y + 8, 7, o({ fill: INK, fillStyle: 'solid' })));
	},
	shield(x, y) {
		add(rc.path(`M ${x} ${y - 32} L ${x + 28} ${y - 20} L ${x + 26} ${y + 6} Q ${x + 20} ${y + 26} ${x} ${y + 34} Q ${x - 20} ${y + 26} ${x - 26} ${y + 6} L ${x - 28} ${y - 20} Z`, o({ fill: '#a5d8ff', fillStyle: 'solid' })));
		add(rc.linearPath([[x - 12, y], [x - 3, y + 10], [x + 14, y - 10]], o({ strokeWidth: 2.6 })));
	},
	plane(x, y) {
		add(rc.polygon([[x - 32, y - 4], [x + 32, y - 26], [x + 8, y + 28], [x - 2, y + 6]], o({ fill: '#b2f2bb', fillStyle: 'solid' })));
		add(rc.line(x - 2, y + 6, x + 32, y - 26, o()));
	},
	boxes(x, y) {
		for (const [dx, dy] of [[-24, 4], [2, 4], [-11, -20]]) add(rc.rectangle(x + dx, y + dy, 24, 22, o({ fill: '#d0bfff', fillStyle: 'solid' })));
	},
	cube(x, y) {
		add(rc.polygon([[x, y - 28], [x + 28, y - 14], [x + 28, y + 14], [x, y + 28], [x - 28, y + 14], [x - 28, y - 14]], o({ fill: '#ffd8a8', fillStyle: 'solid' })));
		add(rc.linearPath([[x - 28, y - 14], [x, y], [x + 28, y - 14]], o()));
		add(rc.line(x, y, x, y + 28, o()));
	},
	drum(x, y) {
		add(rc.rectangle(x - 18, y - 12, 36, 26, o({ fill: '#e9ecef', fillStyle: 'solid', stroke: 'none' })));
		add(rc.line(x - 18, y - 12, x - 18, y + 14, o()));
		add(rc.line(x + 18, y - 12, x + 18, y + 14, o()));
		add(rc.ellipse(x, y + 14, 36, 12, o({ fill: '#e9ecef', fillStyle: 'solid' })));
		add(rc.ellipse(x, y - 12, 36, 12, o({ fill: '#f8f9fa', fillStyle: 'solid' })));
	},
	safe(x, y) {
		add(rc.rectangle(x - 20, y - 18, 40, 36, o({ fill: '#ffc9c9', fillStyle: 'solid' })));
		add(rc.circle(x, y, 16, o()));
		add(rc.line(x, y, x + 6, y - 6, o()));
	},
	heart(x, y) {
		add(rc.path(`M ${x} ${y + 22} C ${x - 40} ${y - 6}, ${x - 16} ${y - 32}, ${x} ${y - 10} C ${x + 16} ${y - 32}, ${x + 40} ${y - 6}, ${x} ${y + 22} Z`, o({ fill: '#ffc9c9', fillStyle: 'solid' })));
	},
	list(x, y) {
		for (const dy of [-16, 0, 16]) add(rc.rectangle(x - 26, y + dy - 6, 52, 12, o({ fill: dy === -16 ? '#a5d8ff' : '#ffffff', fillStyle: 'solid' })));
	},
};

const sketches = {
	'three-parts': {
		seed: 1007,
		draw() {
			const parts = [
				[80, 'bifrost', 'the client', 'on your laptop', 'signs requests', 'with your SSH key', '#ffffff', 'laptop'],
				[490, 'heimdall', 'the gate', 'on the host', 'verifies, queues,', 'pins images', '#e7f5ff', 'shield'],
				[900, 'hermod', 'the hands', 'on the host', 'deploys, checks health,', 'rolls back', '#ebfbee', 'plane'],
			];
			for (const [x, name, role, where, l1, l2, fill, ic] of parts) {
				box(x, 160, 320, 360, fill);
				icon[ic](x + 160, 230);
				text(x + 160, 320, name, 'h');
				text(x + 160, 352, role, 's');
				text(x + 160, 410, l1, 'b');
				text(x + 160, 446, l2, 'b');
				text(x + 160, 496, where, 's');
			}
			arrow([[404, 340], [486, 340]], GO);
			arrow([[814, 340], [896, 340]], GO);
			icon.file(120, 620);
			text(160, 612, 'a deploy file says what a target should run', 'b', 'start');
			text(160, 648, '.deploy/fega-egadev.yml', 'mono big', 'start');
		},
	},

	'deploy-file': {
		seed: 2007,
		draw() {
			box(60, 140, 440, 270, '#ffffff');
			icon.branch(100, 184);
			text(140, 194, 'FEGA-Norway', 'b', 'start');
			add(rc.linearPath([[112, 222], [112, 352]], o({ stroke: SOFT })));
			for (const y of [244, 290, 352]) add(rc.line(112, y, 132, y, o({ stroke: SOFT })));
			text(140, 250, '.deploy/', 'mono big', 'start');
			icon.file(160, 290);
			text(190, 290, 'fega-egadev.yml', 'mono', 'start');
			text(190, 314, 'the stack that stays:  bifrost up', 'sub', 'start');
			icon.file(160, 352);
			text(190, 352, 'fega-egadev-e2e.yml', 'mono', 'start');
			text(190, 376, 'a preview with tests:  bifrost run', 'sub', 'start');
			box(540, 140, 700, 270, '#f1f3f5', { roughness: 0.9 });
			// Tags stay placeholders: a drawn version number goes stale at the next bump.
			[
				'images:',
				'  PROXY:       .../fega-norway:localega-tsd-proxy-<version>',
				'  INTERCEPTOR: .../fega-norway:mq-interceptor-<version>',
				'compose: |',
				'  services:',
				'    proxy:',
				'      image: ${PROXY}',
				'      env_file:',
				'        - ${STACK_PATH}/proxy/.env',
			].forEach((l, i) => text(564, 174 + i * 26, l, 'mono', 'start'));
			const notes = [
				[60, '#ffd8a8', 'images: named, then pinned', 'every tag becomes a digest'],
				[470, '#a5d8ff', 'compose: uses ${NAME} only', 'no image written inline'],
				[880, '#ffc9c9', 'secrets are not in the file', 'env_file points at the host'],
			];
			for (const [x, fill, a, b] of notes) {
				dot(x + 10, 462, fill);
				text(x + 32, 470, a, 'b', 'start');
				text(x + 32, 500, b, 'sub', 'start');
			}
			['change a tag', 'pull request', 'merge', 'bifrost up'].forEach((l, i) => {
				const x = 120 + i * 280;
				box(x, 560, 220, 66, i === 3 ? '#ffec99' : '#ffffff');
				text(x + 110, 602, l, 'c');
				if (i < 3) arrow([[x + 226, 593], [x + 274, 593]], GO);
			});
			text(650, 672, 'a merge deploys nothing by itself: the last step is a person', 'sub');
		},
	},

	architecture: {
		seed: 6007,
		draw() {
			box(300, 190, 965, 320, '#fff9db', { strokeLineDash: [12, 9], roughness: 1.6 });
			text(322, 222, 'egadev VM', 'zone', 'start');

			box(40, 90, 200, 120, '#ffffff');
			icon.branch(90, 150);
			text(165, 146, 'repo', 'name');
			text(165, 172, '.deploy/', 'sub');

			box(40, 270, 200, 200, '#ffffff');
			icon.laptop(140, 318);
			text(140, 380, 'you', 'name');
			icon.key(98, 422);
			icon.file(184, 420);

			box(600, 60, 220, 100, '#ffffff');
			icon.cube(650, 110);
			text(742, 106, 'GHCR', 'name');
			text(742, 132, 'images', 'sub');

			box(330, 290, 120, 130, '#ffffff');
			icon.lock(390, 332);
			text(390, 396, 'nginx', 'name');

			box(510, 250, 220, 210, '#e7f5ff');
			icon.shield(552, 310);
			text(662, 306, 'heimdall', 'name');
			text(662, 332, 'the gate', 'sub');
			text(620, 384, 'verify  queue  pin', 'sub');
			icon.drum(560, 428);
			text(590, 434, 'ledger', 'sub', 'start');

			box(800, 250, 220, 210, '#ebfbee');
			icon.plane(848, 308);
			text(950, 306, 'hermod', 'name');
			text(950, 332, 'the hands', 'sub');
			text(910, 384, 'check  deploy', 'sub');
			text(910, 410, 'roll back', 'sub');

			box(1090, 250, 150, 210, '#ffffff');
			icon.boxes(1165, 300);
			text(1165, 356, 'podman', 'name');
			icon.safe(1132, 418);
			text(1160, 414, 'secrets', 'sub', 'start');
			text(1160, 434, 'stay', 'sub', 'start');

			arrow([[244, 345], [326, 345]], GO);
			text(285, 332, 'signed', 'lbl go');
			arrow([[454, 355], [506, 355]], GO);
			arrow([[734, 335], [796, 335]], GO);
			text(765, 320, 'deploy', 'lbl go');
			arrow([[1024, 345], [1086, 345]], GO);
			arrow([[326, 392], [244, 392]], SOFT);
			text(285, 416, 'log', 'lbl');
			arrow([[796, 380], [734, 380]], SOFT);
			text(765, 404, 'result', 'lbl');
			arrow([[140, 214], [140, 266]], SOFT);
			text(152, 246, 'git', 'lbl', 'start');
			arrow([[640, 246], [668, 164]], SOFT);
			text(600, 208, 'digest', 'lbl');
			arrow([[824, 110], [1165, 110], [1165, 246]], SOFT);
			text(1000, 96, 'pull', 'lbl');
		},
	},

	'heimdall-states': {
		seed: 8007,
		draw() {
			icon.shield(100, 172);
			// The order the verifier checks them in.
			['key listed?', 'under 2 min old?', 'signature valid?', 'nonce unused?', 'role allows it?'].forEach((l, i) => {
				const x = 170 + i * 206;
				box(x, 144, 190, 56, '#e7f5ff');
				text(x + 95, 180, l, 'c');
			});
			text(677, 232, 'a no before the role: 401, and nothing more is said.  a role too low: 403', 'sub');
			// "delivering" waits for hermod's answer, so it carries the delivery timeout.
			const st = [[150, 130, 'accepted', ''], [310, 150, 'validating', 'the file'], [490, 140, 'resolving', 'tag to digest'], [660, 150, 'delivering', '65 min by default']];
			st.forEach(([x, w, l, note], i) => {
				box(x, 330, w, 60, '#ffffff');
				text(x + w / 2, 367, l, 'mono');
				if (note) text(x + w / 2, 418, note, 'sub');
				if (i < 3) arrow([[x + w + 4, 360], [st[i + 1][0] - 4, 360]], GO);
			});
			arrow([[84, 360], [146, 360]], GO);
			box(150, 248, 130, 52, '#fff9db');
			text(215, 281, 'queued', 'mono');
			arrow([[215, 302], [215, 326]], SOFT);
			text(292, 281, 'target busy: wait here', 'sub', 'start');
			box(900, 296, 150, 52, '#ebfbee');
			text(975, 329, 'success', 'mono');
			box(900, 374, 150, 52, '#fff5f5');
			text(975, 407, 'failed', 'mono');
			arrow([[814, 350], [896, 326]], '#2b8a3e');
			arrow([[814, 370], [896, 396]], '#c92a2a');
			icon.drum(90, 520);
			text(140, 520, 'the ledger is SQLite, one row per run', 'b', 'start');
			text(140, 550, 'file, actor, status and the log', 'sub', 'start');
			icon.list(90, 630);
			text(140, 630, 'one run at a time per target', 'b', 'start');
			text(140, 660, 'a staging failure on the host stops the queue', 'sub', 'start');
			icon.cube(740, 524);
			text(790, 520, 'every image is pinned', 'b', 'start');
			text(790, 550, 'to @sha256, from an allowed registry only', 'sub', 'start');
			text(790, 630, 'the id', 'b', 'start');
			text(790, 664, 'deploy-<target>-<label>-<attempt>', 'mono', 'start');
		},
	},

	'hermod-pipeline': {
		seed: 9007,
		draw() {
			const st = [['cube', 'pull images'], ['file', 'render compose'], ['lock', 'check policy'], ['boxes', 'stop current'], ['plane', 'compose up'], ['heart', 'grade health']];
			st.forEach(([ic, l], i) => {
				const x = 100 + i * 190;
				box(x, 140, 150, 110, '#ebfbee');
				icon[ic](x + 75, 195);
				text(x + 75, 284, l, 'c');
				if (i < 5) arrow([[x + 154, 195], [x + 186, 195]], GO);
			});
			text(60, 372, 'healthy', 'c ok', 'start');
			box(60, 384, 250, 84, '#ebfbee');
			text(185, 420, 'new stack', 'b');
			text(185, 450, 'becomes current', 'sub');
			box(330, 384, 250, 84, '#f1f3f5');
			text(455, 420, 'old stack', 'b');
			text(455, 450, 'kept as previous', 'sub');
			text(60, 530, 'not healthy', 'c bad', 'start');
			box(60, 542, 250, 84, '#fff5f5');
			text(185, 578, 'new stack', 'b');
			text(185, 608, 'taken down', 'sub');
			box(330, 542, 250, 84, '#ebfbee');
			text(455, 578, 'old stack', 'b');
			text(455, 608, 'started again', 'sub');
			const notes = [
				['one deploy at a time', 'a second request gets 409'],
				['the policy reads the rendered file', 'what podman will run, not the template'],
				['binds and env files: allowed paths only', 'symlinks are followed before judging'],
				['a preview runs e2e, then always restores', 'it never becomes current'],
			];
			notes.forEach(([a, b], i) => {
				const y = 400 + i * 78;
				dot(662, y - 8, '#b2f2bb');
				text(684, y, a, 'b', 'start');
				text(684, y + 30, b, 'sub', 'start');
			});
		},
	},

	'deploy-steps': {
		seed: 11007,
		draw() {
			const st = [
				['key', 'sign'], ['shield', 'verify'], ['list', 'queue'], ['cube', 'pin images'],
				['lock', 'check policy'], ['boxes', 'compose up'], ['heart', 'health'],
			];
			st.forEach(([ic, label], i) => {
				const x = 70 + i * 170;
				box(x, 230, 140, 130, i === 0 ? '#ffffff' : i < 4 ? '#e7f5ff' : '#ebfbee');
				icon[ic](x + 70, 290);
				text(x + 70, 396, label, 'b');
				if (i < 6) arrow([[x + 144, 295], [x + 166, 295]], GO);
			});
			const brace = (x1, x2, label) => {
				add(rc.linearPath([[x1, 200], [x1, 186], [x2, 186], [x2, 200]], o({ stroke: SOFT })));
				text((x1 + x2) / 2, 172, label, 'zone');
			};
			brace(70, 210, 'you');
			brace(240, 720, 'heimdall');
			brace(750, 1230, 'hermod');
			arrow([[1130, 420], [820, 500]], '#2b8a3e');
			arrow([[1180, 420], [1090, 566]], '#c92a2a');
			box(480, 470, 340, 80, '#ebfbee');
			text(650, 520, 'healthy: done', 'b ok');
			box(700, 572, 540, 105, '#fff5f5');
			text(970, 616, 'not healthy: previous stack comes back', 'b bad');
			text(970, 654, 'queue stops until  bifrost unblock', 's');
		},
	},

	'four-things': {
		seed: 12007,
		draw() {
			const rows = [
				['key', 'only a signed request deploys', 'no token, no password, no dashboard'],
				['branch', 'a merge deploys nothing', 'after it, someone runs  bifrost up'],
				['plane', 'a preview always puts the stack back', 'bifrost run  takes the target for a few minutes'],
				['safe', 'secrets stay on the host', 'the deploy file never carries them'],
			];
			rows.forEach(([ic, a, b], i) => {
				const y = 190 + i * 120;
				icon[ic](110, y);
				text(190, y, a, 'h', 'start');
				text(190, y + 36, b, 's', 'start');
			});
		},
	},
};

// No layout engine here, so text extents are estimated from average glyph widths:
// generous for Kalam, exact enough for a monospace face.
function textBox(t) {
	const em = t.mono ? 0.6 : t.weight === 700 ? 0.56 : 0.52;
	const w = t.s.length * t.size * em;
	const x0 = t.anchor === 'start' ? t.x : t.x - w / 2;
	return [x0, t.y - t.size, x0 + w, t.y + t.size * 0.3];
}

function pathBox(d) {
	const n = d.match(/-?\d*\.?\d+(?:e-?\d+)?/g)?.map(Number) ?? [];
	const b = [Infinity, Infinity, -Infinity, -Infinity];
	for (let i = 0; i + 1 < n.length; i += 2) {
		b[0] = Math.min(b[0], n[i]);
		b[1] = Math.min(b[1], n[i + 1]);
		b[2] = Math.max(b[2], n[i]);
		b[3] = Math.max(b[3], n[i + 1]);
	}
	return b;
}

const round = (d) => d.replace(/-?\d*\.\d+(?:e-?\d+)?/g, (m) => String(Math.round(Number(m) * 10) / 10));

mkdirSync(OUT, { recursive: true });
for (const [name, sketch] of Object.entries(sketches)) {
	svg = document.createElementNS(NS, 'svg');
	rc = rough.svg(svg);
	seed = sketch.seed;
	texts = [];
	sketch.draw();

	const b = [Infinity, Infinity, -Infinity, -Infinity];
	const grow = ([x0, y0, x1, y1]) => {
		b[0] = Math.min(b[0], x0);
		b[1] = Math.min(b[1], y0);
		b[2] = Math.max(b[2], x1);
		b[3] = Math.max(b[3], y1);
	};
	for (const p of svg.querySelectorAll('path')) {
		const d = round(p.getAttribute('d'));
		p.setAttribute('d', d);
		grow(pathBox(d));
	}
	texts.forEach((t) => grow(textBox(t)));

	const pad = 16;
	const [x0, y0, x1, y1] = [b[0] - pad, b[1] - pad, b[2] + pad, b[3] + pad].map(Math.round);
	svg.setAttribute('xmlns', NS);
	svg.setAttribute('viewBox', `${x0} ${y0} ${x1 - x0} ${y1 - y0}`);
	svg.setAttribute('width', x1 - x0);
	svg.setAttribute('height', y1 - y0);
	writeFileSync(join(OUT, `${name}.svg`), svg.outerHTML + '\n');
	console.log(`${name}.svg  ${x1 - x0}x${y1 - y0}`);
}
