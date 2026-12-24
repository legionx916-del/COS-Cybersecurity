/**
 * Minimal, strict JSON Schema validator for tool arguments.
 *
 * Only the keywords the COS tool registry uses are supported. Unknown keywords are ignored, but
 * unknown properties are rejected unless the schema sets `additionalProperties: true`, so a tool
 * never silently receives fields it did not declare.
 */

export interface JsonSchema {
  type?: 'object' | 'array' | 'string' | 'number' | 'integer' | 'boolean' | 'null';
  properties?: Record<string, JsonSchema>;
  required?: string[];
  additionalProperties?: boolean;
  items?: JsonSchema;
  enum?: unknown[];
  pattern?: string;
  minLength?: number;
  maxLength?: number;
  minItems?: number;
  maxItems?: number;
  minimum?: number;
  maximum?: number;
  description?: string;
}

export interface SchemaValidation {
  valid: boolean;
  errors: string[];
}

function check(schema: JsonSchema, value: unknown, path: string, errors: string[]): void {
  if (errors.length >= 16) return;

  if (schema.type) {
    const type = schema.type;
    const ok =
      type === 'object'
        ? value !== null && typeof value === 'object' && !Array.isArray(value)
        : type === 'array'
          ? Array.isArray(value)
          : type === 'integer'
            ? typeof value === 'number' && Number.isInteger(value)
            : type === 'number'
              ? typeof value === 'number' && Number.isFinite(value)
              : type === 'null'
                ? value === null
                : typeof value === type;
    if (!ok) {
      errors.push(`${path}: expected ${type}`);
      return;
    }
  }

  if (schema.enum && !schema.enum.includes(value)) {
    errors.push(`${path}: must be one of ${schema.enum.map((item) => JSON.stringify(item)).join(', ')}`);
  }

  if (typeof value === 'string') {
    if (schema.minLength !== undefined && value.length < schema.minLength) errors.push(`${path}: shorter than ${schema.minLength}`);
    if (schema.maxLength !== undefined && value.length > schema.maxLength) errors.push(`${path}: longer than ${schema.maxLength}`);
    if (schema.pattern && !new RegExp(schema.pattern).test(value)) errors.push(`${path}: does not match ${schema.pattern}`);
  }

  if (typeof value === 'number') {
    if (schema.minimum !== undefined && value < schema.minimum) errors.push(`${path}: below ${schema.minimum}`);
    if (schema.maximum !== undefined && value > schema.maximum) errors.push(`${path}: above ${schema.maximum}`);
  }

  if (Array.isArray(value)) {
    if (schema.minItems !== undefined && value.length < schema.minItems) errors.push(`${path}: fewer than ${schema.minItems} items`);
    if (schema.maxItems !== undefined && value.length > schema.maxItems) errors.push(`${path}: more than ${schema.maxItems} items`);
    if (schema.items) value.forEach((item, index) => check(schema.items as JsonSchema, item, `${path}[${index}]`, errors));
  }

  if (value !== null && typeof value === 'object' && !Array.isArray(value)) {
    const object = value as Record<string, unknown>;
    for (const required of schema.required ?? []) {
      if (!(required in object) || object[required] === undefined) errors.push(`${path}.${required}: required`);
    }
    for (const [key, entry] of Object.entries(object)) {
      const child = schema.properties?.[key];
      if (child) check(child, entry, `${path}.${key}`, errors);
      else if (schema.additionalProperties !== true) errors.push(`${path}.${key}: not permitted by the schema`);
    }
  }
}

export function validateSchema(schema: JsonSchema, value: unknown): SchemaValidation {
  const errors: string[] = [];
  check(schema, value, 'args', errors);
  return { valid: errors.length === 0, errors };
}
