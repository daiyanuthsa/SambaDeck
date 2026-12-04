import { useState, type ReactNode } from 'react';
import {
  Activity,
  FolderKanban,
  HardDrive,
  LayoutDashboard,
  LogOut,
  Menu,
  Trash2,
  Users,
  X,
} from 'lucide-react';
import { useAuth } from '../lib/auth';

export type NavTab = 'overview' | 'users' | 'shares' | 'recycle' | 'audit';

interface AppShellProps {
  activeTab: NavTab;
  onSelectTab: (tab: NavTab) => void;
  children: ReactNode;
}

const navItems: { id: NavTab; label: string; icon: typeof LayoutDashboard }[] = [
  { id: 'overview', label: 'Overview', icon: LayoutDashboard },
  { id: 'users', label: 'Users & Groups', icon: Users },
  { id: 'shares', label: 'Shares Manager', icon: FolderKanban },
  { id: 'recycle', label: 'Recycle Bin', icon: Trash2 },
  { id: 'audit', label: 'Audit Trail', icon: Activity },
];

export function AppShell({ activeTab, onSelectTab, children }: AppShellProps) {
  const { username, logout } = useAuth();
  const [mobileOpen, setMobileOpen] = useState(false);

  const renderNav = () => (
    <nav className="flex-1 px-3 py-4 space-y-1">
      {navItems.map((item) => {
        const Icon = item.icon;
        const active = activeTab === item.id;
        return (
          <button
            key={item.id}
            onClick={() => {
              onSelectTab(item.id);
              setMobileOpen(false);
            }}
            className={`w-full flex items-center gap-3 px-3 py-2.5 rounded-lg text-sm font-medium transition cursor-pointer ${
              active
                ? 'bg-indigo-600/20 text-indigo-300 border border-indigo-500/30'
                : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/60'
            }`}
          >
            <Icon className="w-4 h-4 shrink-0" />
            <span>{item.label}</span>
          </button>
        );
      })}
    </nav>
  );

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex">
      {/* Desktop Sidebar */}
      <aside className="hidden md:flex md:w-64 md:flex-col bg-slate-900 border-r border-slate-800">
        <div className="h-16 px-5 flex items-center gap-3 border-b border-slate-800">
          <div className="p-2 rounded-lg bg-indigo-600/20 text-indigo-400">
            <HardDrive className="w-5 h-5" />
          </div>
          <div>
            <div className="font-bold text-white leading-tight">SambaDeck</div>
            <div className="text-[11px] text-slate-400">Armbian STB NAS</div>
          </div>
        </div>
        {renderNav()}
        <div className="p-4 border-t border-slate-800 flex items-center justify-between">
          <div className="text-xs text-slate-400 truncate">
            Signed in as <span className="text-slate-200 font-medium">{username}</span>
          </div>
          <button
            onClick={() => void logout()}
            title="Logout"
            className="p-2 rounded-lg text-slate-400 hover:text-rose-400 hover:bg-slate-800 transition cursor-pointer"
          >
            <LogOut className="w-4 h-4" />
          </button>
        </div>
      </aside>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 md:hidden flex">
          <div className="fixed inset-0 bg-black/60" onClick={() => setMobileOpen(false)} />
          <aside className="relative w-64 bg-slate-900 border-r border-slate-800 flex flex-col z-10">
            <div className="h-16 px-5 flex items-center justify-between border-b border-slate-800">
              <div className="flex items-center gap-2 font-bold text-white">
                <HardDrive className="w-5 h-5 text-indigo-400" />
                <span>SambaDeck</span>
              </div>
              <button onClick={() => setMobileOpen(false)} className="text-slate-400">
                <X className="w-5 h-5" />
              </button>
            </div>
            {renderNav()}
          </aside>
        </div>
      )}

      {/* Main Content */}
      <div className="flex-1 flex flex-col min-w-0">
        <header className="h-16 md:hidden px-4 bg-slate-900 border-b border-slate-800 flex items-center justify-between">
          <button onClick={() => setMobileOpen(true)} className="p-2 text-slate-300">
            <Menu className="w-5 h-5" />
          </button>
          <span className="font-semibold text-white">SambaDeck</span>
          <button onClick={() => void logout()} className="p-2 text-slate-400 hover:text-rose-400">
            <LogOut className="w-4 h-4" />
          </button>
        </header>
        <main className="flex-1 p-4 md:p-8 max-w-7xl w-full mx-auto">{children}</main>
      </div>
    </div>
  );
}
