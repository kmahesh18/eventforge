import { createContext, useCallback, useContext, useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { API_BASE_URL } from './api';

export interface AuthUser {
  id: string;
  email: string;
  display_name: string;
  avatar_url?: string | null;
  theme_preference: 'light' | 'dark';
  created_at: string;
}

export interface AuthOrg {
  id: string;
  name: string;
  slug: string;
  is_personal: boolean;
  role: 'owner' | 'admin' | 'developer' | 'viewer';
  created_at: string;
}

export interface AuthProject {
  id: string;
  organization_id: string;
  name: string;
  slug: string;
  description: string;
  role: 'owner' | 'admin' | 'developer' | 'viewer';
  created_at: string;
}

interface AuthContextValue {
  loading: boolean;
  authenticated: boolean;
  user: AuthUser | null;
  csrfToken: string;
  organizations: AuthOrg[];
  projects: AuthProject[];
  activeProject: AuthProject | null;
  setActiveProjectId: (id: string) => void;
  refresh: () => Promise<void>;
  logout: () => Promise<void>;
}

// Module-level session metadata (never stored in localStorage; CSRF is memory-only).
let currentCsrfToken = '';
let currentProjectId = '';

export function getAuthHeaders(): Record<string, string> {
  const h: Record<string, string> = {};
  if (currentCsrfToken) h['X-CSRF-Token'] = currentCsrfToken;
  if (currentProjectId) h['X-Project-ID'] = currentProjectId;
  return h;
}

export function setMemoryCsrfToken(token: string) {
  currentCsrfToken = token;
}

const AuthContext = createContext<AuthContextValue>({
  loading: true,
  authenticated: false,
  user: null,
  csrfToken: '',
  organizations: [],
  projects: [],
  activeProject: null,
  setActiveProjectId: () => {},
  refresh: async () => {},
  logout: async () => {},
});

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const queryClient = useQueryClient();
  const [loading, setLoading] = useState(true);
  const [authenticated, setAuthenticated] = useState(false);
  const [user, setUser] = useState<AuthUser | null>(null);
  const [csrfToken, setCsrfToken] = useState('');
  const [organizations, setOrganizations] = useState<AuthOrg[]>([]);
  const [projects, setProjects] = useState<AuthProject[]>([]);
  const [activeProjectIdState, setActiveProjectIdState] = useState<string>('');

  const setActiveProjectId = useCallback((id: string) => {
    currentProjectId = id;
    setActiveProjectIdState(id);
    void queryClient.invalidateQueries();
  }, [queryClient]);

  const refresh = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE_URL}/api/v1/auth/me`, {
        credentials: 'include',
        headers: currentProjectId ? { 'X-Project-ID': currentProjectId } : {},
      });
      if (!res.ok) {
        setAuthenticated(false);
        setUser(null);
        return;
      }
      const data = (await res.json()) as {
        authenticated: boolean;
        user?: AuthUser;
        csrf_token?: string;
        organizations?: AuthOrg[];
        projects?: AuthProject[];
        active_project?: { id: string };
      };
      if (!data.authenticated || !data.user) {
        setAuthenticated(false);
        setUser(null);
        currentCsrfToken = '';
        currentProjectId = '';
        setCsrfToken('');
        setActiveProjectIdState('');
        return;
      }
      setAuthenticated(true);
      setUser(data.user);
      currentCsrfToken = data.csrf_token ?? '';
      setCsrfToken(currentCsrfToken);
      setOrganizations(data.organizations ?? []);
      const projs = data.projects ?? [];
      setProjects(projs);
      const validCurrent = projs.some((p) => p.id === currentProjectId);
      if ((!currentProjectId || !validCurrent) && projs.length > 0) {
        const picked = data.active_project?.id || projs[0].id;
        currentProjectId = picked;
        setActiveProjectIdState(picked);
      }
      void queryClient.invalidateQueries();
    } catch {
      setAuthenticated(false);
    } finally {
      setLoading(false);
    }
  }, [queryClient]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const logout = useCallback(async () => {
    await fetch(`${API_BASE_URL}/api/v1/auth/logout`, {
      method: 'POST',
      credentials: 'include',
      headers: getAuthHeaders(),
    });
    currentCsrfToken = '';
    currentProjectId = '';
    setAuthenticated(false);
    setUser(null);
    setCsrfToken('');
    setOrganizations([]);
    setProjects([]);
    setActiveProjectIdState('');
    void queryClient.invalidateQueries();
  }, [queryClient]);

  const activeProject = projects.find((p) => p.id === activeProjectIdState) ?? projects[0] ?? null;

  return (
    <AuthContext.Provider
      value={{
        loading,
        authenticated,
        user,
        csrfToken,
        organizations,
        projects,
        activeProject,
        setActiveProjectId,
        refresh,
        logout,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  return useContext(AuthContext);
}
