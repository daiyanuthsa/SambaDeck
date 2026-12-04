import { useState } from 'react';
import { AuthProvider, useAuth } from './lib/auth';
import { AppShell, type NavTab } from './components/AppShell';
import { Login } from './pages/Login';
import { Dashboard } from './pages/Dashboard';
import { UsersGroups } from './pages/UsersGroups';
import { Shares } from './pages/Shares';

function MainApp() {
  const { username, loading } = useAuth();
  const [activeTab, setActiveTab] = useState<NavTab>('overview');

  if (loading) {
    return (
      <div className="min-h-screen bg-slate-950 text-slate-400 flex items-center justify-center text-sm">
        Loading SambaDeck...
      </div>
    );
  }

  if (!username) {
    return <Login />;
  }

  return (
    <AppShell activeTab={activeTab} onSelectTab={setActiveTab}>
      {activeTab === 'overview' && <Dashboard />}
      {activeTab === 'users' && <UsersGroups />}
      {activeTab === 'shares' && <Shares />}
      {(activeTab === 'recycle' || activeTab === 'audit') && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-8 text-center text-slate-400 text-sm">
          Module <span className="text-white font-medium">{activeTab}</span> will be implemented in T7.5.
        </div>
      )}
    </AppShell>
  );
}

export function App() {
  return (
    <AuthProvider>
      <MainApp />
    </AuthProvider>
  );
}

export default App;
