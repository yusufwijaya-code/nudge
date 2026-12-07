import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { BehaviorSubject, of } from 'rxjs';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { AdminUsersComponent } from './admin-users.component';
import { AdminService, UserRow } from '../../../core/services/admin.service';
import { AuthService } from '../../../core/services/auth.service';
import { ChatAppService } from '../../../core/services/chat-app.service';
import { ConfirmService } from '../../../core/ui/confirm.service';
import { ToastService } from '../../../core/ui/toast.service';

const base = {
  userName: '', createdDate: '', jiraAccountId: '', hasCredential: false, credentialMasked: '', chatAppActivated: false,
  chatAppActivatedDate: null, chatSender: null, effectiveChatSender: 'operator' as const, isAdmin: false, isOwner: false, flagActive: true,
};
const users: UserRow[] = [
  { ...base, userId: 1, email: 'a@esb.co.id' },
  { ...base, userId: 2, email: 'b@esb.co.id' },
];

describe('AdminUsersComponent › Tambah User and Monitor', () => {
  let fixture: ComponentFixture<AdminUsersComponent>;
  let admin: jasmine.SpyObj<AdminService>;
  let toast: jasmine.SpyObj<ToastService>;

  beforeEach(() => {
    admin = jasmine.createSpyObj('AdminService', ['listUsers', 'addUser']);
    admin.listUsers.and.returnValue(of({ users }));
    toast = jasmine.createSpyObj('ToastService', ['success', 'error', 'info', 'show']);
    TestBed.configureTestingModule({
      imports: [AdminUsersComponent],
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap({}) } } },
        { provide: AdminService, useValue: admin },
        { provide: ConfirmService, useValue: jasmine.createSpyObj('ConfirmService', ['ask']) },
        { provide: AuthService, useValue: { currentUser$: new BehaviorSubject({ email: 'yusuf.wijaya@esb.co.id', isAdmin: true, isOwner: true }) } },
        { provide: ToastService, useValue: toast },
        { provide: ChatAppService, useValue: { status: signal({ operatorName: 'Yusuf Wijaya' }), load: () => of({}) } },
      ],
    });
    fixture = TestBed.createComponent(AdminUsersComponent);
    fixture.detectChanges();
  });

  const el = () => fixture.nativeElement as HTMLElement;

  it('has a Monitor action on every row that opens the read-only monitor page', () => {
    const links = el().querySelectorAll<HTMLAnchorElement>('[data-act="monitor"]');
    expect(links.length).toBe(2);
    expect(links[0].getAttribute('href')).toBe('/admin/users/1/monitor');
    expect(links[1].getAttribute('href')).toBe('/admin/users/2/monitor');
  });

  it('opens and closes the Tambah User dialog', () => {
    expect(el().querySelector('[data-add-user-dialog]')).toBeNull();
    el().querySelector<HTMLButtonElement>('[data-add-user]')!.click();
    fixture.detectChanges();
    expect(el().querySelector('[data-add-user-dialog]')).not.toBeNull();

    el().querySelector<HTMLButtonElement>('[data-au-cancel]')!.click();
    fixture.detectChanges();
    expect(el().querySelector('[data-add-user-dialog]')).toBeNull();
  });

  it('reloads the list and confirms after a user is added', async () => {
    const added: UserRow = { ...base, userId: 3, email: 'benni.simarmata@esb.co.id' };
    admin.addUser.and.returnValue(of(added));
    admin.listUsers.and.returnValue(of({ users: [...users, added] }));
    el().querySelector<HTMLButtonElement>('[data-add-user]')!.click();
    fixture.detectChanges();
    await fixture.whenStable(); // NgForm registers its ngModel controls in a microtask

    const email = el().querySelector<HTMLInputElement>('[data-au-email]')!;
    email.value = 'benni.simarmata@esb.co.id';
    email.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    el().querySelector<HTMLButtonElement>('[data-au-submit]')!.click();
    fixture.detectChanges();

    expect(toast.success).toHaveBeenCalledWith('User ditambahkan', 'benni.simarmata@esb.co.id');
    expect(el().querySelector('[data-add-user-dialog]')).toBeNull();
    expect(el().querySelectorAll('tbody tr').length).toBe(3);
  });
});
