import { describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AuthProvider } from '../lib/auth';
import { LearnPage } from '../pages/LearnPage';
import { QUIZ_BANK } from '../data/quizBank';
import { ARCH_NODES, JOB_LIFECYCLE_STEPS, DB_TABLES } from '../data/learnData';

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={qc}>
      <AuthProvider>
        <MemoryRouter>{ui}</MemoryRouter>
      </AuthProvider>
    </QueryClientProvider>
  );
}

describe('EventForge Phase 6 Interactive Learning Centre', () => {
  it('contains 100 unique quiz questions spanning all 12 learning tracks', () => {
    expect(QUIZ_BANK.length).toBeGreaterThanOrEqual(100);
    const ids = new Set(QUIZ_BANK.map((q) => q.id));
    expect(ids.size).toBe(QUIZ_BANK.length);
    const tracks = new Set(QUIZ_BANK.map((q) => q.track));
    expect(tracks.size).toBe(12);
    for (const q of QUIZ_BANK) {
      expect(q.options.length).toBe(4);
      expect(q.answer).toBeGreaterThanOrEqual(0);
      expect(q.answer).toBeLessThan(4);
    }
  });

  it('provides 17 architecture components, 18 job lifecycle steps, and DB schema docs', () => {
    expect(ARCH_NODES.length).toBe(17);
    expect(JOB_LIFECYCLE_STEPS.length).toBe(18);
    expect(DB_TABLES.length).toBeGreaterThanOrEqual(10);
  });

  it('renders interactive architecture map and updates inspector on component click', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ total: 83, modules: [] }), { status: 200 })
    );
    render(wrap(<LearnPage section="architecture" />));
    expect(screen.getByText(/Click any EventForge component/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /PostgreSQL 17/i }));
    expect(screen.getByText(/127\.0\.0\.1:5432/i)).toBeInTheDocument();
  });

  it('renders interactive 18-step job lifecycle and advances step on Next click', () => {
    render(wrap(<LearnPage section="job-lifecycle" />));
    expect(screen.getByText(/Step 1 of 18/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(screen.getByText(/Step 2 of 18/i)).toBeInTheDocument();
  });

  it('renders algorithm playground and detects injected DAG cycle', () => {
    render(wrap(<LearnPage section="algorithms" />));
    expect(screen.getByText(/VALID DAG/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Inject Cycle Edge/i }));
    expect(screen.getByText(/REJECTED \(HTTP 400\)/i)).toBeInTheDocument();
  });

  it('renders quiz engine and reveals explanation when an option is selected', () => {
    render(wrap(<LearnPage section="quizzes" />));
    expect(screen.getByText(/Question 1 \/ 100/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /B\./i }));
    expect(screen.getByText(/Explanation:/i)).toBeInTheDocument();
  });
});
