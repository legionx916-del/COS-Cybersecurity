import esprimaNamespace from 'esprima';

const esprima = esprimaNamespace?.parseScript
  ? esprimaNamespace
  : (esprimaNamespace?.default ?? esprimaNamespace);

/**
 * Deterministic Verification Layer.
 *
 * The model reasons probabilistically; this layer checks its claims against
 * code-level facts. A claim that cannot be backed by structure is rejected as
 * a hallucination instead of being reported as a finding.
 */
export class SecurityAuditVerifier {
  static verifyFinding(modelFinding, fileContent) {
    const type = String(modelFinding?.type ?? '').toUpperCase();
    const content = String(fileContent ?? '');

    if (!content) {
      return { verified: false, confidence: 'NO_CONTENT', reason: 'Target file content unavailable.' };
    }

    try {
      switch (type) {
        // Static rules emit SQL_CONCAT; model claims usually say SQL_INJECTION.
        case 'SQL_INJECTION':
        case 'SQL_CONCAT':
          return SecurityAuditVerifier.verifySqlInjection(content);
        case 'EVAL_USAGE':
          return SecurityAuditVerifier.verifyPattern(
            content,
            /\beval\s*\(/,
            'eval() call present in source.',
            'No eval() call found.',
          );
        case 'SHELL_EXEC':
          return SecurityAuditVerifier.verifyPattern(
            content,
            /(?:child_process|execSync|\bexec\s*\(|\bspawn\s*\(|subprocess\.|os\.system)/,
            'Process execution call present in source.',
            'No process execution call found.',
          );
        case 'HARDCODED_SECRET':
          return SecurityAuditVerifier.verifyPattern(
            content,
            /(?:(?:api[_-]?key|secret|token|password|passwd)\s*[:=]\s*['"][^'"]{8,}['"]|-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----)/i,
            'Hardcoded credential material present.',
            'No hardcoded credential material found.',
          );
        case 'PATH_TRAVERSAL':
          return SecurityAuditVerifier.verifyPattern(
            content,
            /\.\.\//,
            'Parent-directory reference present.',
            'No parent-directory reference found.',
          );
        default:
          return {
            verified: false,
            confidence: 'UNKNOWN_TYPE',
            reason: 'No deterministic rules matching finding type.',
          };
      }
    } catch (parseError) {
      return { verified: false, confidence: 'UNPARSEABLE', reason: 'Target file has syntax errors.' };
    }
  }

  static verifyPattern(content, regex, passReason, failReason) {
    const matched = regex.test(content);
    return {
      verified: matched,
      confidence: matched ? 'CONFIRMED' : 'REJECTED_HALLUCINATION',
      reason: matched ? passReason : failReason,
    };
  }

  /**
   * AST-backed check: a real concatenation or template literal must be passed
   * to a call before SQL injection can be confirmed.
   */
  static verifySqlInjection(content) {
    let ast = null;
    try {
      ast = esprima.parseScript(content, { loc: true });
    } catch {
      try {
        ast = esprima.parseModule(content, { loc: true });
      } catch {
        return SecurityAuditVerifier.verifyPattern(
          content,
          /(?:SELECT|INSERT|UPDATE|DELETE)[^;]{0,120}\+/i,
          'Dynamic SQL assembly detected by pattern scan.',
          'No string concatenation found in query execution.',
        );
      }
    }

    // One hop of deterministic taint tracking: a concatenated string assigned to
    // a variable and later passed to a query sink is still real injection.
    const tainted = new Set();
    const sinks = [];

    const isDynamicString = (value) =>
      value?.type === 'TemplateLiteral' ||
      (value?.type === 'BinaryExpression' && value.operator === '+');

    SecurityAuditVerifier.traverseAST(ast, (node) => {
      if (
        node?.type === 'VariableDeclarator' &&
        node.id?.type === 'Identifier' &&
        isDynamicString(node.init)
      ) {
        tainted.add(node.id.name);
      }

      if (
        node?.type === 'AssignmentExpression' &&
        node.left?.type === 'Identifier' &&
        isDynamicString(node.right)
      ) {
        tainted.add(node.left.name);
      }

      if (node?.type !== 'CallExpression') return;

      const callee = node.callee;
      const name = callee?.property?.name ?? callee?.name ?? '';
      if (!/^(query|execute|raw|prepare)$/i.test(String(name))) return;

      sinks.push(node.arguments?.[0]);
    });

    const vulnerabilityConfirmed = sinks.some((firstArg) => {
      if (!firstArg) return false;
      if (isDynamicString(firstArg)) return true;
      return firstArg.type === 'Identifier' && tainted.has(firstArg.name);
    });

    return {
      verified: vulnerabilityConfirmed,
      confidence: vulnerabilityConfirmed ? 'CONFIRMED' : 'REJECTED_HALLUCINATION',
      reason: vulnerabilityConfirmed
        ? 'Dynamic SQL assembly detected in AST.'
        : 'No string concatenation found in query execution.',
    };
  }

  static traverseAST(node, visitor) {
    if (!node || typeof node !== 'object') return;
    visitor(node);
    for (const key of Object.keys(node)) {
      const value = node[key];
      if (Array.isArray(value)) {
        for (const item of value) {
          if (item && typeof item === 'object' && typeof item.type === 'string') {
            SecurityAuditVerifier.traverseAST(item, visitor);
          }
        }
      } else if (value && typeof value === 'object' && typeof value.type === 'string') {
        SecurityAuditVerifier.traverseAST(value, visitor);
      }
    }
  }
}

export function verifyFindings(findings = [], contents = new Map()) {
  return findings.map((finding) => {
    const content = contents.get(finding.file) ?? contents.get(finding.targetFile) ?? '';
    const verdict = SecurityAuditVerifier.verifyFinding(
      { type: finding.type, targetFile: finding.file ?? finding.targetFile },
      content,
    );
    return {
      ...finding,
      verification: verdict,
      evidence: {
        type: finding.type,
        file: finding.file ?? finding.targetFile ?? null,
        line: finding.line ?? null,
        reason: verdict.reason,
      },
    };
  });
}
