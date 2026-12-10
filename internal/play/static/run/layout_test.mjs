// Run by TestBuildJSRodataBounds with node: node layout_test.mjs IN OUT writes IN with the
// layout record patched by build.js rodataBounds to OUT, and prints whether it wrote it.
import { readFileSync, writeFileSync } from 'node:fs';
import { rodataBounds } from './build.js';

const b = new Uint8Array(readFileSync(process.argv[2]));
console.log(rodataBounds(b) ? 'written' : 'unchanged');
writeFileSync(process.argv[3], b);
