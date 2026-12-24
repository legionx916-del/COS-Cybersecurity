import fs from 'node:fs';
import path from 'node:path';

const LANGUAGE_BY_EXTENSION = Object.freeze({
  '.js': 'javascript',
  '.mjs': 'javascript',
  '.cjs': 'javascript',
  '.jsx': 'javascript',
  '.ts': 'typescript',
  '.tsx': 'typescript',
  '.py': 'python',
  '.go': 'go',
  '.rs': 'rust',
  '.kt': 'kotlin',
  '.java': 'java',
  '.rb': 'ruby',
  '.php': 'php',
  '.cs': 'csharp',
  '.sh': 'shell',
  '.sql': 'sql',
  '.json': 'json',
  '.yml': 'yaml',
  '.yaml': 'yaml',
  '.toml': 'toml',
  '.md': 'markdown',
});

const IMPORT_PATTERNS = Object.freeze([
  { language: 'javascript', regex: /(?:from\s+['"]([^'"]+)['"])|(?:require\(\s*['"]([^'"]+)['"]\s*\))/g },
  { language: 'typescript', regex: /(?:from\s+['"]([^'"]+)['"])|(?:import\(\s*['"]([^'"]+)['"]\s*\))/g },
  { language: 'python', regex: /^(?:from\s+([\w.]+)\s+import|import\s+([\w.]+))/gm },
  { language: 'go', regex: /^\s*"([\w./-]+)"\s*$/gm },
  { language: 'rust', regex: /^\s*use\s+([\w:]+)/gm },
]);

const FUNCTION_PATTERNS = Object.freeze([
  /(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/g,
  /(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?\(/g,
  /^\s*def\s+([A-Za-z_]\w*)/gm,
  /^func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)/gm,
  /^\s*(?:pub\s+)?fn\s+([A-Za-z_]\w*)/gm,
]);

const ROUTE_PATTERNS = Object.freeze([
  /\.(get|post|put|patch|delete)\(\s*['"`]([^'"`]+)['"`]/g,
  /@app\.route\(\s*['"]([^'"]+)['"]/g,
]);

const SECRET_HINTS = Object.freeze([
  /(?:api[_-]?key|secret|token|password|passwd)\s*[:=]\s*['"][^'"]{8,}['"]/gi,
  /-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----/g,
  /\bsk-[A-Za-z0-9]{20,}\b/g,
]);

function guessLanguage(filePath) {
  const ext = path.extname(filePath).toLowerCase();
  if (LANGUAGE_BY_EXTENSION[ext]) return LANGUAGE_BY_EXTENSION[ext];
  if (path.basename(filePath).startsWith('.env')) return 'dotenv';
  return 'unknown';
}

function collect(patternList, content, groups = 1) {
  const found = new Set();
  for (const pattern of patternList) {
    pattern.lastIndex = 0;
    let match;
    while ((match = pattern.exec(content)) !== null) {
      // Patterns without capture groups (e.g. secret hints) still produce a hit:
      // fall back to the whole match instead of silently dropping it.
      const captured = match
        .slice(1, groups + 1)
        .find((v) => typeof v === 'string' && v.length > 0);
      const value = captured ?? (match[0] ? match[0].slice(0, 200) : undefined);
      if (value) found.add(value);
      if (found.size > 200) return [...found];
    }
  }
  return [...found];
}

/**
 * Extracts deterministic metadata for one artifact. Never stores raw content:
 * verification phases re-read specific files through the tool sandbox instead.
 */
export function parseArtifact(file, { maxFileSizeKB = 256 } = {}) {
  let content = '';

  try {
    const stat = fs.statSync(file.fullPath);
    if (stat.size > maxFileSizeKB * 1024) return null;
    content = fs.readFileSync(file.fullPath, 'utf8');
  } catch {
    return null;
  }

  if (content.includes('\u0000')) return null;

  const language = guessLanguage(file.path);
  const lines = content.split('\n');
  const relevantImports = IMPORT_PATTERNS.filter((p) => p.language === language);

  const imports = relevantImports.length
    ? collect(relevantImports.map((p) => p.regex), content, 2)
    : [];

  return {
    path: file.path,
    size: file.size,
    language,
    lineCount: lines.length,
    imports,
    functions: collect(FUNCTION_PATTERNS, content, 1),
    routes: collect(ROUTE_PATTERNS, content, 2),
    secretHints: collect(SECRET_HINTS, content, 1),
    hasEval: /\beval\s*\(/.test(content),
    hasShellExec: /(?:child_process|execSync|exec\(|spawn\(|subprocess\.|os\.system)/.test(content),
    hasSqlConcat: /(?:SELECT|INSERT|UPDATE|DELETE)[^;]{0,120}\+/.test(content),
    hasPathTraversal: /\.\.\//.test(content),
  };
}
