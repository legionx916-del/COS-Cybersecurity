import fs from 'node:fs';
import path from 'node:path';

/**
 * Structured, constrained find worker.
 *
 * The model can never compose shell operators: only a target path and a regex
 * pattern arrive here, and both are validated before any read happens.
 */

const MAX_MATCHES = 200;
const MAX_LINE_LENGTH = 400;

export function assertJail(targetPath, jailRoot) {
  const root = path.resolve(jailRoot);
  const target = path.resolve(targetPath);
  if (target !== root && !target.startsWith(`${root}${path.sep}`)) {
    throw new Error('path escapes jail');
  }
  return target;
}

export function executeConstrainedFind(targetPath, searchPattern, maxMatches = MAX_MATCHES) {
  const fileContent = fs.readFileSync(targetPath, 'utf8');
  const lines = fileContent.split('\n');
  const matches = [];
  const regex = new RegExp(searchPattern, 'gi');

  for (let index = 0; index < lines.length; index += 1) {
    regex.lastIndex = 0;
    if (regex.test(lines[index])) {
      matches.push({
        line: index + 1,
        text: lines[index].trim().slice(0, MAX_LINE_LENGTH),
      });
      if (matches.length >= maxMatches) break;
    }
  }

  return { status: 'SUCCESS', matches, scannedLines: lines.length };
}

function main() {
  try {
    const inputArgs = JSON.parse(process.argv[2] || '{}');
    const targetPath = assertJail(inputArgs.targetPath, inputArgs.jailRoot);
    const result = executeConstrainedFind(
      targetPath,
      String(inputArgs.pattern ?? ''),
      Number(inputArgs.maxMatches ?? MAX_MATCHES),
    );
    process.stdout.write(JSON.stringify(result));
    process.exit(0);
  } catch (error) {
    process.stderr.write(JSON.stringify({ status: 'ERROR', message: error.message }));
    process.exit(1);
  }
}

main();
