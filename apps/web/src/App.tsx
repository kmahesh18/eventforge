import { BrowserRouter, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MotionConfig } from 'motion/react';
import { AuthProvider } from './lib/auth';
import { Layout } from './components/Layout';
import { LandingPage } from './pages/LandingPage';
import { WorkspacePage } from './pages/WorkspacePage';
import { PlaygroundPage } from './pages/PlaygroundPage';
import { JobsPage } from './pages/JobsPage';
import { JobDetailPage } from './pages/JobDetailPage';
import { WorkersPage } from './pages/WorkersPage';
import { DocsPage } from './pages/DocsPage';
import { BatchesPage } from './pages/BatchesPage';
import { BatchDetailPage } from './pages/BatchDetailPage';
import { DeadLettersPage } from './pages/DeadLettersPage';
import { PerfLabPage } from './pages/PerfLabPage';
import { DatasetInspectPage } from './pages/DatasetInspectPage';
import { AuthPage } from './pages/AuthPage';
import { WorkflowsPage } from './pages/WorkflowsPage';
import { SchedulesPage } from './pages/SchedulesPage';
import { DevelopersPage } from './pages/DevelopersPage';
import { SettingsPage } from './pages/SettingsPage';
import { InfrastructurePage } from './pages/InfrastructurePage';
import { LearnPage } from './pages/LearnPage';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      staleTime: 1500,
    },
  },
});

export function App() {
  return (
    <MotionConfig reducedMotion="user">
      <QueryClientProvider client={queryClient}>
        <AuthProvider>
          <BrowserRouter>
            <Routes>
              <Route element={<Layout />}>
                <Route path="/" element={<LandingPage />} />
                <Route path="/login" element={<AuthPage mode="login" />} />
                <Route path="/register" element={<AuthPage mode="register" />} />
                <Route path="/workspace" element={<WorkspacePage />} />
                <Route path="/batches" element={<BatchesPage />} />
                <Route path="/batches/:id" element={<BatchDetailPage />} />
                <Route path="/datasets" element={<DatasetInspectPage />} />
                <Route path="/perf-lab" element={<PerfLabPage />} />
                <Route path="/playground" element={<PlaygroundPage />} />
                <Route path="/jobs" element={<JobsPage />} />
                <Route path="/jobs/:id" element={<JobDetailPage />} />
                <Route path="/dead-letters" element={<DeadLettersPage />} />
                <Route path="/workers" element={<WorkersPage />} />
                <Route path="/workflows" element={<WorkflowsPage />} />
                <Route path="/schedules" element={<SchedulesPage />} />
                <Route path="/developers" element={<DevelopersPage />} />
                <Route path="/infrastructure" element={<InfrastructurePage />} />
                <Route path="/learn" element={<LearnPage section="overview" />} />
                <Route path="/learn/modules" element={<LearnPage section="modules" />} />
                <Route path="/learn/modules/:id" element={<LearnPage section="module-detail" />} />
                <Route path="/learn/architecture" element={<LearnPage section="architecture" />} />
                <Route path="/learn/job-lifecycle" element={<LearnPage section="job-lifecycle" />} />
                <Route path="/learn/database" element={<LearnPage section="database" />} />
                <Route path="/learn/algorithms" element={<LearnPage section="algorithms" />} />
                <Route path="/learn/infrastructure" element={<LearnPage section="infrastructure" />} />
                <Route path="/learn/labs" element={<LearnPage section="labs" />} />
                <Route path="/learn/quizzes" element={<LearnPage section="quizzes" />} />
                <Route path="/learn/interview" element={<LearnPage section="interview" />} />
                <Route path="/learn/revision" element={<LearnPage section="revision" />} />
                <Route path="/settings" element={<SettingsPage />} />
                <Route path="/docs" element={<DocsPage />} />
              </Route>
            </Routes>
          </BrowserRouter>
        </AuthProvider>
      </QueryClientProvider>
    </MotionConfig>
  );
}

export default App;
