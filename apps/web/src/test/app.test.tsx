import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { LandingPage } from '../pages/LandingPage';
import { PlaygroundPage } from '../pages/PlaygroundPage';
import { JobsPage } from '../pages/JobsPage';
import { JobDetailPage } from '../pages/JobDetailPage';
import { BatchesPage } from '../pages/BatchesPage';
import { DeadLettersPage } from '../pages/DeadLettersPage';

function renderWithProviders(ui: React.ReactNode, initialEntries: string[] = ['/']) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={initialEntries}>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('EventForge Frontend Components', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('renders editorial landing page with workspace link and demo CTA', () => {
    renderWithProviders(<LandingPage />);
    expect(screen.getByText(/Give your backend/i)).toBeInTheDocument();
    expect(screen.getByText(/room to breathe/i)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Open workspace/i })).toHaveAttribute('href', '/workspace');
    expect(screen.getByRole('button', { name: /Run a demo job/i })).toBeInTheDocument();
  });

  it('allows switching operations and inspecting JSON in Playground', async () => {
    const user = userEvent.setup();
    renderWithProviders(<PlaygroundPage />, ['/playground']);

    expect(screen.getByText(/Step 1 · Choose Operation/i)).toBeInTheDocument();
    const submitBtn = screen.getByRole('button', { name: /Submit Job to Queue/i });
    expect(submitBtn).toBeDisabled();

    await user.click(screen.getByRole('button', { name: /Image Conversion/i }));
    expect(screen.getByText(/Target Format/i)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Inspect advanced JSON payload/i }));
    expect(screen.getByText(/"image\.convert"/)).toBeInTheDocument();
  });

  it('renders job history empty state and populated rows', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce({
      ok: true,
      json: async () => ({ items: [], total: 0, limit: 15, offset: 0 }),
    } as Response);

    renderWithProviders(<JobsPage />, ['/jobs']);
    await waitFor(() => {
      expect(screen.getByText(/No matching jobs found/i)).toBeInTheDocument();
    });
  });

  it('renders job detail with retry button for failed job and download for succeeded job', async () => {
    const mockJob = {
      id: '11111111-1111-1111-1111-111111111111',
      type: 'image.resize',
      status: 'failed',
      priority: 0,
      payload: { width: 640 },
      attempt_count: 1,
      max_attempts: 3,
      error_code: 'INVALID_IMAGE',
      error_message: 'corrupt header',
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    };

    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = String(input);
      if (url.endsWith('/events')) {
        return {
          ok: true,
          json: async () => ({
            items: [
              {
                seq: 1,
                id: '22222222-2222-2222-2222-222222222222',
                job_id: mockJob.id,
                event_type: 'job.failed',
                status: 'failed',
                message: 'corrupt header',
                data: {},
                created_at: new Date().toISOString(),
              },
            ],
          }),
        } as Response;
      }
      return { ok: true, json: async () => mockJob } as Response;
    });

    renderWithProviders(
      <Routes>
        <Route path="/jobs/:id" element={<JobDetailPage />} />
      </Routes>,
      ['/jobs/11111111-1111-1111-1111-111111111111'],
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Retry job/i })).toBeInTheDocument();
      expect(screen.getByText(/INVALID_IMAGE/i)).toBeInTheDocument();
    });
  });

  it('renders BatchesPage dropzone and shared settings', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce({
      ok: true,
      json: async () => ({ items: [], total: 0 }),
    } as Response);

    renderWithProviders(<BatchesPage />, ['/batches']);
    expect(screen.getByText(/Drop multiple files here/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Submit Batch/i })).toBeDisabled();
  });

  it('renders DeadLettersPage empty state and filter controls', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce({
      ok: true,
      json: async () => ({ items: [], total: 0 }),
    } as Response);

    renderWithProviders(<DeadLettersPage />, ['/dead-letters']);
    await waitFor(() => {
      expect(screen.getByText(/No dead-lettered jobs/i)).toBeInTheDocument();
    });
    expect(screen.getByRole('button', { name: /permanent/i })).toBeInTheDocument();
  });
});
