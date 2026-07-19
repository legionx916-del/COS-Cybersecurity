import { NextResponse } from 'next/server';
import { createConnection } from 'net';

function transmitToQuantumBridge(message: string): Promise<string> {
    return new Promise((resolve, reject) => {
        const client = createConnection('/tmp/cos_runtime.sock', () => {
            client.write(`QUANTUM_INGRESS:${message}`);
        });

        client.on('data', (data) => {
            resolve(data.toString().trim());
            client.end();
        });

        client.on('error', (err) => {
            reject(err);
        });
    });
}

export async function POST(request: Request) {
    try {
        const body = await request.json();
        const rawPrompt = body.raw_prompt || '';

        const bridgeResponse = await transmitToQuantumBridge(rawPrompt);

        const parts = bridgeResponse.split('|');
        const statusSegment = parts[0]?.trim() || 'SUCCESS: QUANTUM_CLEAR';
        const telemetrySegment = parts[1]?.trim() || 'QUBITS: 0';
        const payloadSegment = parts[2]?.trim() || '';

        return NextResponse.json({
            status: 'QUANTUM_LINK_ACTIVE',
            payload: statusSegment,
            telemetry: telemetrySegment,
            quantum_token: payloadSegment
        });
    } catch (error: any) {
        return NextResponse.json({
            status: 'QUANTUM_LINK_DISCONNECTED',
            payload: 'WILLOW_CORE_NOT_RESPONDING',
            telemetry: 'QUBITS: OFFLINE',
            quantum_token: ''
        }, { status: 500 });
    }
}
