import { ComponentFixture, TestBed } from '@angular/core/testing';
import { of, throwError } from 'rxjs';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { AdminUserMonitorComponent } from './admin-user-monitor.component';
import { AdminService, UserRow } from '../../../core/services/admin.service';
import { BoardsResponse } from '../../../core/services/board-context.service';
import { BoardResponse, TicketCard } from '../../../core/services/dashboard.service';

const user: UserRow = {
  userId: 7, email: 'benni.simarmata@esb.co.id', userName: 'Benni Simarmata', flagActive: true, createdDate: '2026-12-07',
  jiraAccountId: '712020:abc', hasCredential: false, credentialMasked: '', chatAppActivated: false, chatAppActivatedDate: null,
  chatSender: 'operator', effectiveChatSender: 'operator', isAdmin: false, isOwner: false,
};

function card(over: Partial<TicketCard>): TicketCard {
  return {
    issueKey: 'CORE-1', summary: 'Ticket', status: 'Code Process', issueURL: 'https://jira/browse/CORE-1', boardId: 28,
    hasBudgetDetail: true, storyPoints: 0.5, elapsedSeconds: 600, budgetSeconds: 1800, elapsedLabel: '10m', remainingLabel: '20m',
    deadlineLabel: '', counting: false, ...over,
  };
}

describe('AdminUserMonitorComponent', () => {
  let fixture: ComponentFixture<AdminUserMonitorComponent>;
  let admin: jasmine.SpyObj<AdminService>;

  function setup(board: BoardResponse | Error, boards: { reviewTracked?: boolean }[] = [{ reviewTracked: true }]) {
    admin = jasmine.createSpyObj('AdminService', ['getUser', 'getUserBoard', 'listUserBoards']);
    admin.getUser.and.returnValue(of(user));
    admin.listUserBoards.and.returnValue(of({ boards: boards.map((b) => ({ boardId: 28, name: 'Core', projectKey: 'CORE', activeSprint: { id: 1, name: 'S', startDate: '', endDate: '' }, ticketCount: 1, hasCustomSettings: false, muted: { active: false, forever: false }, ...b })) } as BoardsResponse));
    admin.getUserBoard.and.returnValue(board instanceof Error ? throwError(() => board) : of(board));
    TestBed.configureTestingModule({
      imports: [AdminUserMonitorComponent],
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { snapshot: { paramMap: convertToParamMap({ id: '7' }) } } },
        { provide: AdminService, useValue: admin },
      ],
    });
    fixture = TestBed.createComponent(AdminUserMonitorComponent);
    fixture.detectChanges();
  }

  const text = () => fixture.nativeElement.textContent as string;

  it('loads the board of the user in the URL', () => {
    setup({ columns: [] });
    expect(admin.getUser).toHaveBeenCalledWith(7);
    expect(admin.getUserBoard).toHaveBeenCalledWith(7);
    expect(text()).toContain('Benni Simarmata');
    expect(text()).toContain('benni.simarmata@esb.co.id');
  });

  it('shows Code Process and Code Review tickets with budget, and no move buttons', () => {
    setup({
      columns: [
        { status: 'Code Process', cards: [card({ issueKey: 'CORE-11', summary: 'Working one' })] },
        { status: 'CODE REVIEW', cards: [card({ issueKey: 'CORE-12', summary: 'In review', status: 'CODE REVIEW' })] },
        { status: 'Done', cards: [card({ issueKey: 'CORE-13', status: 'Done' })] },
      ],
    });
    const active = fixture.nativeElement.querySelector('[data-card="active"]') as HTMLElement;
    const review = fixture.nativeElement.querySelector('[data-card="review"]') as HTMLElement;
    expect(active.textContent).toContain('CORE-11');
    expect(active.textContent).toContain('Berjalan');
    expect(active.textContent).not.toContain('CORE-12');
    expect(review.textContent).toContain('CORE-12');
    expect(text()).not.toContain('CORE-13');
    expect(fixture.nativeElement.querySelector('.ticket-actions')).toBeNull();
    expect(fixture.nativeElement.querySelector('.ticket-row button')).toBeNull();
    expect((fixture.nativeElement.querySelector('[data-stat="active"]') as HTMLElement).textContent).toContain('1');
    expect((fixture.nativeElement.querySelector('[data-stat="review"]') as HTMLElement).textContent).toContain('1');
  });

  it('counts a ticket over its budget', () => {
    setup({ columns: [{ status: 'Code Process', cards: [card({ elapsedSeconds: 3600, budgetSeconds: 1800 })] }] });
    expect((fixture.nativeElement.querySelector('[data-stat="overdue"]') as HTMLElement).textContent).toContain('1');
    expect(text()).toContain('Lewat');
  });

  it('hides review tickets of a board that does not count review time', () => {
    setup(
      { columns: [{ status: 'Code Review', cards: [card({ issueKey: 'OMS-5', status: 'Code Review' })] }] },
      [{ reviewTracked: false }],
    );
    expect((fixture.nativeElement.querySelector('[data-card="review"]') as HTMLElement).textContent).not.toContain('OMS-5');
  });

  it('shows the empty states when nothing is in Code Process or review', () => {
    setup({ columns: [] });
    expect(text()).toContain('Tidak ada tiket di Code Process.');
    expect(text()).toContain('Tidak ada tiket yang sedang di-review.');
  });

  it('nests a subtask under its parent', () => {
    setup({
      columns: [{ status: 'Code Process', cards: [card({ issueKey: 'CORE-21', parentKey: 'CORE-20', parentSummary: 'The parent', parentStatus: 'Code Process', relation: 'subtask' })] }],
    });
    expect(fixture.nativeElement.querySelector('[data-parent="CORE-20"]')).not.toBeNull();
    expect(fixture.nativeElement.querySelector('.ticket-branches')?.textContent).toContain('CORE-21');
  });

  it('shows an error with a retry when the board fails to load', () => {
    setup(Object.assign(new Error('x'), { status: 500 }));
    expect(fixture.nativeElement.querySelector('[data-error]')?.textContent).toContain('Gagal memuat');
    admin.getUserBoard.and.returnValue(of({ columns: [] }));
    (fixture.nativeElement.querySelector('.empty-state button') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('[data-error]')).toBeNull();
  });

  it('shows "User tidak ditemukan" on a 404', () => {
    setup(Object.assign(new Error('x'), { status: 404 }));
    expect(text()).toContain('User tidak ditemukan');
  });

  it('reloads on demand', () => {
    setup({ columns: [] });
    admin.getUserBoard.calls.reset();
    (fixture.nativeElement.querySelector('[data-refresh]') as HTMLButtonElement).click();
    expect(admin.getUserBoard).toHaveBeenCalledWith(7);
  });
});
