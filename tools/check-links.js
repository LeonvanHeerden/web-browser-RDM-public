#!/usr/bin/env node
// Checks the links between the Markdown files of the repository: the file exists, and so does the
// heading behind a #. Links to other sites are not opened; links to this repository on GitHub
// (…/blob/main/…) are looked up in the working copy.
// RELEASE_NOTES.md must also stay short enough for a GitHub release (at most 125,000 characters).
// Usage: node tools/check-links.js [folder]     (exit code 1 on dead links)
'use strict';
const fs = require('fs');
const path = require('path');

const root = path.resolve(process.argv[2] || path.join(__dirname, '..'));
const HERE = /^https:\/\/github\.com\/vedranius\/web-browser-RDM-public\/(?:blob|tree)\/main\/?/;

function markdownFiles(dir) {
  return fs.readdirSync(dir, {withFileTypes: true}).flatMap(e => {
    if (e.name === 'node_modules' || e.name === '.git') return [];
    const p = path.join(dir, e.name);
    return e.isDirectory() ? markdownFiles(p) : e.name.endsWith('.md') ? [p] : [];
  });
}

// The text without code: a [x](y) inside a code block or `code` is no link, a # there no heading.
function lines(src, keepCode) {
  let fence = '';
  return src.split('\n').map(l => {
    const m = l.match(/^\s*(```+|~~~+)/);
    if (m && (!fence || m[1].startsWith(fence))) { fence = fence ? '' : m[1]; return ''; }
    return fence ? '' : keepCode ? l : l.replace(/(`+)(?!`).*?[^`]\1(?!`)/g, '');
  });
}

// GitHub's name of a heading: lower case, only letters, digits, - and _, spaces become -; a second one gets -1.
const seen = new Map();
function anchors(file) {
  if (seen.has(file)) return seen.get(file);
  const names = new Set(), count = {};
  for (const l of lines(fs.readFileSync(file, 'utf8'), true)) {
    for (const m of l.matchAll(/<[a-z][^>]*\s(?:id|name)="([^"]+)"/gi)) names.add(m[1]);
    const h = l.match(/^ {0,3}#{1,6}\s+(.*?)\s*#*\s*$/);
    if (!h) continue;
    const s = h[1].replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1').split(/<[^>]+>/).join('').toLowerCase().replace(/[^\p{L}\p{M}\p{N}\-_ ]/gu, '').replace(/ /g, '-');
    names.add(count[s] ? `${s}-${count[s]}` : s);
    count[s] = (count[s] || 0) + 1;
  }
  seen.set(file, names);
  return names;
}

let dead = 0, links = 0;
const files = markdownFiles(root);
for (const file of files) {
  lines(fs.readFileSync(file, 'utf8')).forEach((l, i) => {
    const targets = [...l.matchAll(/\]\(<?([^)\s>]+)>?(?:\s+"[^"]*")?\)/g), ...l.matchAll(/^\s*\[[^\]]+\]:\s+(\S+)/g), ...l.matchAll(/<(?:a|img)\s[^>]*(?:href|src)="([^"]+)"/gi)].map(m => m[1]);
    for (const url of targets) {
      const own = HERE.test(url);
      if (!own && /^([a-z][a-z0-9+.-]*:|\/\/)/i.test(url)) continue;
      links++;
      const [rel, anchor] = url.replace(HERE, '').split('#');
      const from = own || rel.startsWith('/') ? root : path.dirname(file);
      const name = decodeURIComponent(rel.split('?')[0]);
      const target = name || own ? path.join(from, name) : file;
      const say = what => { dead++; console.error(`${path.relative(root, file)}:${i + 1}: ${what}: ${url}`); };
      if (!target.startsWith(root) || !fs.existsSync(target)) say('no such file');
      else if (anchor && target.endsWith('.md') && !anchors(target).has(decodeURIComponent(anchor))) say('no such heading');
    }
  });
}
const notes = path.join(root, 'RELEASE_NOTES.md');
if (fs.existsSync(notes) && fs.readFileSync(notes, 'utf8').length > 100000) {
  console.error('RELEASE_NOTES.md: more than 100,000 characters; remove the oldest "Included from" sections, CHANGELOG.md keeps them');
  process.exit(1);
}
if (dead) { console.error(`${dead} dead link(s)`); process.exit(1); }
console.log(`Link check: ${links} links in ${files.length} Markdown files, ok`);
