/**
 * Geometry for the Legion tesseract.
 *
 * The four sandboxes are the four cells of a four-cube that share the x and w axes: fixing
 * x and w leaves one cell per sandbox, and every cell is a square face of eight vertices.
 * Edges are classified by the axis they run along. Edges along y or z stay inside a cell and
 * are drawn in the sandbox's colour; edges along x or w connect two cells and are the gray
 * shared bus. That is the literal tesseract: sixteen vertices, thirty-two edges, four faces.
 */

export type SandboxId = 'trinity' | 'inference' | 'cos_qvm' | 'memory';

export interface SandboxMeta {
  readonly label: string;
  readonly color: string;
  readonly role: string;
}

export const SANDBOX_ORDER: readonly SandboxId[] = ['trinity', 'inference', 'cos_qvm', 'memory'] as const;

export const SANDBOX_META: Record<SandboxId, SandboxMeta> = {
  trinity: { label: 'Trinity', color: '#00e5a0', role: 'intent analysis and agent routing' },
  inference: { label: 'Inference', color: '#7aa2f7', role: 'local model probing and features' },
  cos_qvm: { label: 'COS-QVM', color: '#c792ea', role: 'statevector evaluation' },
  memory: { label: 'Memory', color: '#ffb020', role: 'durable crossing records' },
};

export type Vec4 = [number, number, number, number];

export interface TessPoint {
  x: number;
  y: number;
  depth: number;
}

export interface TessVertex {
  readonly index: number;
  readonly position: Vec4;
  readonly cell: SandboxId;
}

export interface TessEdge {
  readonly id: string;
  readonly a: number;
  readonly b: number;
  readonly kind: 'face' | 'bus';
}

export interface ViewAngles {
  xw: number;
  yw: number;
  yz: number;
}

const CELL_SIGNS: Record<SandboxId, readonly [number, number]> = {
  trinity: [1, 1],
  inference: [1, -1],
  cos_qvm: [-1, 1],
  memory: [-1, -1],
};

const CELL_LOOKUP: Record<string, SandboxId> = {
  '1|1': 'trinity',
  '1|-1': 'inference',
  '-1|1': 'cos_qvm',
  '-1|-1': 'memory',
};

function signOf(bits: number, axis: number): number {
  return (bits >> axis) & 1 ? 1 : -1;
}

export const VERTICES: readonly TessVertex[] = Array.from({ length: 16 }, (_, bits) => {
  const x = signOf(bits, 0);
  const y = signOf(bits, 1);
  const z = signOf(bits, 2);
  const w = signOf(bits, 3);
  return {
    index: bits,
    position: [x, y, z, w] as Vec4,
    cell: CELL_LOOKUP[`${x}|${w}`],
  };
});

export const EDGES: readonly TessEdge[] = (() => {
  const edges: TessEdge[] = [];
  for (let bits = 0; bits < 16; bits += 1) {
    for (let axis = 0; axis < 4; axis += 1) {
      const other = bits ^ (1 << axis);
      if (other < bits) continue;
      edges.push({
        id: `${bits}:${other}`,
        a: bits,
        b: other,
        kind: axis === 0 || axis === 3 ? 'bus' : 'face',
      });
    }
  }
  return edges;
})();

function vertexIndex(cell: SandboxId, y: number, z: number): number {
  const [x, w] = CELL_SIGNS[cell];
  return (x > 0 ? 1 : 0) | (y > 0 ? 2 : 0) | (z > 0 ? 4 : 0) | (w > 0 ? 8 : 0);
}

export const FACE_POLYGONS: Record<SandboxId, readonly number[]> = {
  trinity: [
    vertexIndex('trinity', -1, -1),
    vertexIndex('trinity', 1, -1),
    vertexIndex('trinity', 1, 1),
    vertexIndex('trinity', -1, 1),
  ],
  inference: [
    vertexIndex('inference', -1, -1),
    vertexIndex('inference', 1, -1),
    vertexIndex('inference', 1, 1),
    vertexIndex('inference', -1, 1),
  ],
  cos_qvm: [
    vertexIndex('cos_qvm', -1, -1),
    vertexIndex('cos_qvm', 1, -1),
    vertexIndex('cos_qvm', 1, 1),
    vertexIndex('cos_qvm', -1, 1),
  ],
  memory: [
    vertexIndex('memory', -1, -1),
    vertexIndex('memory', 1, -1),
    vertexIndex('memory', 1, 1),
    vertexIndex('memory', -1, 1),
  ],
};

function rotatePlane(point: Vec4, i: number, j: number, angle: number): void {
  const cos = Math.cos(angle);
  const sin = Math.sin(angle);
  const a = point[i];
  const b = point[j];
  point[i] = a * cos - b * sin;
  point[j] = a * sin + b * cos;
}

/** Projects a four-dimensional point through the two 4D rotations, then perspective, then 2D. */
export function project(position: Vec4, angles: ViewAngles, scale: number, centerX: number, centerY: number): TessPoint {
  const point: Vec4 = [position[0], position[1], position[2], position[3]];
  rotatePlane(point, 0, 3, angles.xw);
  rotatePlane(point, 1, 3, angles.yw);
  rotatePlane(point, 1, 2, angles.yz);

  const distance = 3.1;
  const w = point[3];
  const perspective = distance / (distance - w);

  return {
    x: centerX + point[0] * perspective * scale,
    y: centerY + point[1] * perspective * scale,
    depth: w,
  };
}

function buildBusGraph(): number[][] {
  const graph: number[][] = Array.from({ length: 16 }, () => []);
  for (const edge of EDGES) {
    if (edge.kind !== 'bus') continue;
    graph[edge.a].push(edge.b);
    graph[edge.b].push(edge.a);
  }
  return graph;
}

const BUS_GRAPH = buildBusGraph();

/**
 * Shortest path between two cells along bus edges only, as vertex indices. One hop for
 * adjacent faces, two for opposite faces. Returns null when the cells are the same.
 */
export function busRoute(from: SandboxId, to: SandboxId): readonly number[] | null {
  if (from === to) return null;

  const starts = VERTICES.filter((vertex) => vertex.cell === from).map((vertex) => vertex.index);
  const goals = new Set(VERTICES.filter((vertex) => vertex.cell === to).map((vertex) => vertex.index));

  const previous = new Map<number, number | null>();
  const queue: number[] = [];

  for (const start of starts) {
    previous.set(start, null);
    queue.push(start);
  }

  while (queue.length > 0) {
    const current = queue.shift() as number;
    if (goals.has(current)) {
      const path: number[] = [];
      let node: number | null = current;
      while (node !== null) {
        path.unshift(node);
        node = previous.get(node) ?? null;
      }
      return path;
    }
    for (const next of BUS_GRAPH[current]) {
      if (previous.has(next)) continue;
      previous.set(next, current);
      queue.push(next);
    }
  }

  return null;
}

/** Position along a projected route, interpolating in four dimensions before projecting. */
export function pointAlongRoute(
  route: readonly number[],
  progress: number,
  angles: ViewAngles,
  scale: number,
  centerX: number,
  centerY: number,
): TessPoint {
  const segments = Math.max(1, route.length - 1);
  const clamped = Math.min(0.999999, Math.max(0, progress));
  const scaled = clamped * segments;
  const index = Math.min(segments - 1, Math.floor(scaled));
  const local = scaled - index;

  const a = VERTICES[route[index]].position;
  const b = VERTICES[route[index + 1]].position;
  const mixed: Vec4 = [
    a[0] + (b[0] - a[0]) * local,
    a[1] + (b[1] - a[1]) * local,
    a[2] + (b[2] - a[2]) * local,
    a[3] + (b[3] - a[3]) * local,
  ];

  return project(mixed, angles, scale, centerX, centerY);
}

export function isSandboxId(value: string): value is SandboxId {
  return (SANDBOX_ORDER as readonly string[]).includes(value);
}

/** Route cache: the geometry never changes, so a pair is solved once. */
const ROUTE_CACHE = new Map<string, readonly number[] | null>();

export function routeFor(from: string, to: string): readonly number[] | null {
  if (!isSandboxId(from) || !isSandboxId(to)) return null;
  const key = `${from}>${to}`;
  if (!ROUTE_CACHE.has(key)) ROUTE_CACHE.set(key, busRoute(from, to));
  return ROUTE_CACHE.get(key) ?? null;
}
