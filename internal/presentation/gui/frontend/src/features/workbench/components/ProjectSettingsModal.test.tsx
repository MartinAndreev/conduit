import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ProjectSettingsModal } from './ProjectSettingsModal';
import { mockBots } from '@/shared/test/mock-data';
import type { CatalogEntryDTO, EffectiveBotProfile, ProjectSettingsDTO } from '@/shared/api/types';

const entry: CatalogEntryDTO = {
  project: {
    id: 'proj-conduit',
    name: 'conduit-go',
    canonical_path: '/Users/dev/conduit-go',
  },
  directory: { kind: 'available', canonical_path: '/Users/dev/conduit-go', name: 'conduit-go' },
};

const bots: EffectiveBotProfile[] = [
  {
    ...mockBots[0],
    id: 'backend',
    name: 'Backend',
    enabled: true,
    excluded_projects: [],
  },
  {
    ...mockBots[1],
    id: 'frontend',
    name: 'Frontend',
    enabled: true,
    excluded_projects: ['proj-conduit'],
  },
];

describe('ProjectSettingsModal', () => {
  it('loads settings, adds a PM mapping, toggles bot membership, and saves', async () => {
    const onLoadSettings = vi.fn<(_: string) => Promise<ProjectSettingsDTO>>().mockResolvedValue({
      project_id: 'proj-conduit',
      display_name: 'Conduit',
      default_base_branch: 'feature/go-migration',
      pm_mappings: [{ provider: 'linear', team: 'CON', project_key: 'Go Rewrite' }],
    });
    const onSave = vi.fn().mockResolvedValue(undefined);
    const onClose = vi.fn();

    render(
      <ProjectSettingsModal
        open
        entry={entry}
        bots={bots}
        onClose={onClose}
        onLoadSettings={onLoadSettings}
        onSave={onSave}
      />,
    );

    await waitFor(() => {
      expect(screen.getByDisplayValue('Conduit')).toBeInTheDocument();
    });
    expect(screen.getByDisplayValue('CON')).toBeInTheDocument();
    expect(screen.getByDisplayValue('Go Rewrite')).toBeInTheDocument();

    // Add a second PM mapping row
    fireEvent.click(screen.getByRole('button', { name: /add mapping/i }));
    const team2 = screen.getByLabelText('Mapping team 2');
    fireEvent.change(team2, { target: { value: 'KOM' } });

    // Toggle Frontend bot ON for this project
    fireEvent.click(screen.getByRole('checkbox', { name: /frontend/i }));

    // Apply GitHub Read-Only auto-approve preset
    fireEvent.click(screen.getByRole('button', { name: /GitHub Read-Only/i }));

    fireEvent.click(screen.getByRole('button', { name: /save settings/i }));

    await waitFor(() => {
      expect(onSave).toHaveBeenCalledWith(
        expect.objectContaining({
          projectId: 'proj-conduit',
          displayName: 'Conduit',
          defaultBaseBranch: 'feature/go-migration',
          setupCommand: '',
          pmMappings: [
            { provider: 'linear', team: 'CON', project_key: 'Go Rewrite' },
            { provider: 'linear', team: 'KOM', project_key: undefined },
          ],
          selectedBotIds: ['backend', 'frontend'],
          autoApproveRules: expect.arrayContaining([
            expect.objectContaining({ kind: 'command', pattern: 'gh pr checks *' }),
            expect.objectContaining({ kind: 'network', pattern: 'github.com' }),
          ]),
        }),
      );
    });
    expect(onClose).toHaveBeenCalled();
  });
});
