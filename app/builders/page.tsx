import type { Metadata } from 'next';
import BuilderOrchestrator from '@/components/builders/BuilderOrchestrator';
import './builders.css';

export const metadata: Metadata = {
  title: 'All Builders — multi-AI build orchestrator',
  description:
    'Route every workstream of a project to the AI builder that fits best, with handoff packets, an operating protocol and a launch checklist.',
};

export default function BuildersPage() {
  return <BuilderOrchestrator />;
}
