import { createReadStream } from 'node:fs';
import { stat } from 'node:fs/promises';
import path from 'node:path';
import { Readable } from 'node:stream';
import { NextResponse } from 'next/server';

export const dynamic = 'force-dynamic';

/**
 * Serves a build artifact by name.
 *
 * Next records the public directory at build time, so a file dropped into public/downloads after a
 * build is not routable. This handler reads the allowlisted file from disk on every request, which
 * keeps the APK and the source bundle downloadable without rebuilding the app.
 */
const ARTIFACTS: Record<string, string> = {
  'isi-launcher-1.1.apk': 'application/vnd.android.package-archive',
  'isi-launcher.apk': 'application/vnd.android.package-archive',
  'ISI-Legion-2.0.zip': 'application/zip',
  'ISI-Launcher-1.0.zip': 'application/zip',
};

export async function GET(_request: Request, context: { params: Promise<{ file: string }> }) {
  const { file } = await context.params;
  const contentType = ARTIFACTS[file];

  if (!contentType) {
    return NextResponse.json({ error: 'unknown artifact', file }, { status: 404 });
  }

  const location = path.join(process.cwd(), 'public', 'downloads', file);

  try {
    const info = await stat(location);
    if (!info.isFile()) {
      return NextResponse.json({ error: 'artifact is not a file', file }, { status: 404 });
    }

    const stream = Readable.toWeb(createReadStream(location)) as ReadableStream<Uint8Array>;

    return new NextResponse(stream, {
      headers: {
        'Content-Type': contentType,
        'Content-Length': String(info.size),
        'Content-Disposition': `attachment; filename="${file}"`,
        'Cache-Control': 'no-store',
      },
    });
  } catch {
    return NextResponse.json({ error: 'artifact is not on disk', file }, { status: 404 });
  }
}
