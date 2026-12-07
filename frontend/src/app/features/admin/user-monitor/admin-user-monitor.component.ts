import { Component, DestroyRef, NgZone, computed, inject, signal } from '@angular/core';
import { DecimalPipe, NgTemplateOutlet } from '@angular/common';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { AdminService, UserRow } from '../../../core/services/admin.service';
import { BoardSummary } from '../../../core/services/board-context.service';
import { TicketCard } from '../../../core/services/dashboard.service';
import { LiveClockService } from '../../../core/services/live-clock.service';
import { LiveTime, liveTime } from '../../../core/live-time';
import { IconComponent } from '../../../shared/ui/icon.component';
import { IssueTypeIconComponent } from '../../../shared/ui/issue-type-icon.component';
import { UserAvatarComponent, adminUserAvatarUrl } from '../../../shared/ui/user-avatar.component';
import { ActiveTicket, TicketNode, shortDuration, sortNodes, toTree, whenLabel, withBudget } from '../../dashboard/home/home.component';

const CODE_PROCESS = 'code process';
const CODE_REVIEW = 'code review';
/** Same cadence as the user's own dashboard: the poller updates sessions every 10s. */
const REFRESH_MS = 30_000;

/**
 * Admin › User › Monitor: a read-only view of one user's "Sedang dikerjakan"
 * and "Sedang di-review" cards, as they see them on their dashboard — without
 * the buttons that move a ticket (a move runs as that user in Jira).
 */
@Component({
  selector: 'app-admin-user-monitor',
  standalone: true,
  imports: [DecimalPipe, NgTemplateOutlet, RouterLink, IconComponent, IssueTypeIconComponent, UserAvatarComponent],
  templateUrl: './admin-user-monitor.component.html',
  styles: `.monitor-actions { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; justify-content: flex-end; }`,
})
export class AdminUserMonitorComponent {
  private admin = inject(AdminService);
  protected readonly avatarUrl = adminUserAvatarUrl;
  protected readonly dur = shortDuration;
  protected clock = inject(LiveClockService);
  protected userId = Number(inject(ActivatedRoute).snapshot.paramMap.get('id'));

  protected user = signal<UserRow | null>(null);
  protected notFound = signal(false);
  protected loading = signal(true);
  protected error = signal<string | null>(null);
  protected refreshing = signal(false);
  protected updatedAt = signal<string>('');
  protected cards = signal<TicketCard[]>([]);
  /** Subtasks/linked items outside the sprint: they only feed these two cards. */
  protected related = signal<TicketCard[]>([]);
  /** The user's boards: which of them count review time (CORE). */
  protected boards = signal<BoardSummary[]>([]);

  protected live(t: TicketCard): LiveTime {
    return liveTime(t, this.clock.now());
  }

  private all = computed(() => [...this.cards(), ...this.related()]);

  protected active = computed<ActiveTicket[]>(() =>
    withBudget(this.all().filter((c) => c.status.toLowerCase() === CODE_PROCESS)),
  );

  /** Review counts toward the budget on boards that track it; unknown boards: show them all. */
  protected reviewing = computed<ActiveTicket[]>(() => {
    const boards = this.boards();
    return withBudget(
      this.all().filter(
        (c) => c.status.toLowerCase() === CODE_REVIEW && (boards.length === 0 || !!boards.find((b) => b.boardId === c.boardId)?.reviewTracked),
      ),
    );
  });

  protected activeTree = computed(() => sortNodes(toTree(this.active())));
  protected reviewTree = computed(() => sortNodes(toTree(this.reviewing())));

  protected overdueCount = computed(
    () => [...this.active(), ...this.reviewing()].filter((t) => t.hasBudgetDetail && t.level === 'over').length,
  );

  constructor() {
    this.admin.getUser(this.userId).subscribe({
      next: (u) => this.user.set(u),
      error: (err) => {
        if (err?.status === 404) this.notFound.set(true);
      },
    });
    this.admin.listUserBoards(this.userId).subscribe({
      next: (res) => this.boards.set(res.boards ?? []),
      error: () => undefined,
    });
    this.load();

    // Outside the zone so the endless timer never keeps the app "unstable";
    // a hidden tab skips the cycle and catches up when shown.
    const zone = inject(NgZone);
    const timer = zone.runOutsideAngular(() => setInterval(() => zone.run(() => this.load(true)), REFRESH_MS));
    const onVisible = () => {
      if (!document.hidden) this.load(true);
    };
    document.addEventListener('visibilitychange', onVisible);
    inject(DestroyRef).onDestroy(() => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisible);
    });
  }

  /** `silent` = background cycle: no skeleton, and a failed cycle keeps what is shown. */
  protected load(silent = false): void {
    if (silent && (document.hidden || this.refreshing())) return;
    if (!silent) this.error.set(null);
    this.refreshing.set(true);
    this.admin.getUserBoard(this.userId).subscribe({
      next: (res) => {
        this.cards.set((res.columns ?? []).flatMap((c) => c.cards ?? []));
        this.related.set(res.related ?? []);
        this.updatedAt.set(whenLabel(new Date().toISOString()));
        this.loading.set(false);
        this.refreshing.set(false);
        this.error.set(null);
      },
      error: (err) => {
        this.refreshing.set(false);
        if (silent) return;
        this.loading.set(false);
        this.error.set(err?.status === 404 ? null : 'Gagal memuat tiket user dari Jira, coba lagi');
        if (err?.status === 404) this.notFound.set(true);
      },
    });
  }

  /** Jira link of a header-only parent: its branch's link with the parent key. */
  protected parentURL(node: TicketNode): string {
    const url = node.branches[0]?.issueURL ?? '';
    return url ? url.replace(/[^/]+$/, node.key) : '';
  }
}
