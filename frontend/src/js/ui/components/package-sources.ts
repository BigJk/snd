import m from 'mithril';

import { PackageRepositories, PackageRepository, RepositoryAuth, RepositoryView } from 'js/types/package-repository';
import * as API from 'js/core/api';
import { encodeRouteParam } from 'js/core/route-param';
import store, { settings } from 'js/core/store';

import Button from 'js/ui/shoelace/button';
import IconButton from 'js/ui/shoelace/icon-button';
import Input from 'js/ui/shoelace/input';
import Modal from 'js/ui/shoelace/modal';
import Select from 'js/ui/shoelace/select';

import HorizontalProperty from 'js/ui/components/horizontal-property';
import Flex from 'js/ui/components/layout/flex';
import { openPromptModal } from 'js/ui/components/modals/prompt';
import PropertyHeader from 'js/ui/components/view-layout/property-header';

import { popPortal, pushPortal } from 'js/ui/portal';
import { dialogWarning, error, success } from 'js/ui/toast';

const credentialText: Record<RepositoryView['credential'], string> = {
	none: 'Public',
	stored: 'Credential stored',
	missing: 'No credential stored',
	unavailable: 'Credential store unavailable',
};

type EditProps = {
	repository: RepositoryView | null;
	// Type of a new repository, an existing one keeps its type.
	type?: PackageRepository['type'];
	credentialStore: PackageRepositories['credentialStore'];
	onSaved: () => void;
};

/**
 * Modal to add or edit an HTTP or git package repository. The credential can only be replaced or
 * removed, the stored one is never shown.
 */
const editModal = (props: EditProps) => (): m.Component => {
	const repo: PackageRepository = props.repository
		? {
				id: props.repository.id,
				name: props.repository.name,
				type: props.repository.type,
				url: props.repository.url,
				auth: props.repository.auth ? { ...props.repository.auth } : undefined,
			}
		: { id: '', name: '', type: props.type, url: '' };
	const git = repo.type === 'git';
	let credential = '';
	let saving = false;

	const save = () => {
		saving = true;
		API.exec<RepositoryView>(API.SAVE_PACKAGE_REPOSITORY, repo, credential)
			.then(() => {
				success(`Saved '${repo.name}'`);
				props.onSaved();
				popPortal();
			})
			.catch(error)
			.finally(() => {
				saving = false;
				m.redraw();
			});
	};

	const removeCredential = () => {
		API.exec<void>(API.DELETE_PACKAGE_REPOSITORY_CREDENTIAL, repo.id)
			.then(() => {
				success('Removed the stored credential');
				props.onSaved();
				popPortal();
			})
			.catch(error);
	};

	const setScheme = (scheme: string) => {
		repo.auth = scheme ? { ...repo.auth, scheme: scheme as RepositoryAuth['scheme'] } : undefined;
	};

	const credentialDescription = () => {
		if (!props.credentialStore.available) {
			return `Only public repositories can be used, ${props.credentialStore.problem ?? 'no secure credential store is available'}.`;
		}
		const stored = props.repository?.credential === 'stored' ? ' Leave empty to keep the stored credential.' : '';
		const changed = props.repository ? ' Changing the URL or authentication removes the stored credential.' : '';
		return `Stored in the ${props.credentialStore.name}, never in the settings or exports.${stored}${changed}`;
	};

	return {
		view: () =>
			m(
				Modal,
				{
					title: props.repository ? 'Edit Repository' : git ? 'Add Git Repository' : 'Add HTTP Repository',
					icon: 'cloud-download',
					onClose: popPortal,
					loading: saving,
				},
				[
					m(
						HorizontalProperty,
						{ label: 'Name', description: 'Shown in the workshop.', bottomBorder: true, centered: true },
						m(Input, { value: repo.name, placeholder: 'My Repository', onChange: (value) => (repo.name = value) }),
					),
					git
						? m(
								HorizontalProperty,
								{ label: 'Repository URL', description: 'Clone URL of the git repository (https).', bottomBorder: true, centered: true },
								m(Input, { value: repo.url, placeholder: 'https://example.com/group/repository.git', onChange: (value) => (repo.url = value) }),
							)
						: m(
								HorizontalProperty,
								{ label: 'Index URL', description: 'URL of the repository index (https).', bottomBorder: true, centered: true },
								m(Input, { value: repo.url, placeholder: 'https://example.com/snd/index.json', onChange: (value) => (repo.url = value) }),
							),
					m(
						HorizontalProperty,
						{
							label: 'Authentication',
							description: git
								? 'For GitHub, GitLab or Gitea use your user name and an access token as password. It is only sent to the origin of the repository URL.'
								: 'How the credential is sent. It is only sent to the origin of the index URL.',
							bottomBorder: true,
							centered: true,
						},
						m(Select, {
							keys: git ? ['basic', 'bearer'] : ['bearer', 'header', 'basic'],
							names: git ? ['User name and password', 'Bearer token'] : ['Bearer token', 'Custom header', 'User name and password'],
							selected: repo.auth?.scheme ?? null,
							placeholder: 'None (public)',
							clearable: true,
							onInput: (e) => setScheme(e.value),
						}),
					),
					repo.auth?.scheme === 'header'
						? m(
								HorizontalProperty,
								{ label: 'Header Name', description: 'For example Private-Token or Deploy-Token.', bottomBorder: true, centered: true },
								m(Input, { value: repo.auth.header ?? '', placeholder: 'Private-Token', onChange: (value) => (repo.auth!.header = value) }),
							)
						: null,
					repo.auth?.scheme === 'basic'
						? m(
								HorizontalProperty,
								{ label: 'User Name', description: 'User name for basic authentication.', bottomBorder: true, centered: true },
								m(Input, { value: repo.auth.username ?? '', onChange: (value) => (repo.auth!.username = value) }),
							)
						: null,
					repo.auth
						? m(
								HorizontalProperty,
								{
									label: repo.auth.scheme === 'basic' ? 'Password' : 'Token',
									description: credentialDescription(),
									bottomBorder: true,
									centered: true,
								},
								m(Input, {
									type: 'password',
									value: credential,
									disabled: !props.credentialStore.available,
									placeholder: props.repository?.credential === 'stored' ? '••••••••' : '',
									onChange: (value) => (credential = value),
								}),
							)
						: null,
					m(Flex, { justify: 'between', className: '.mt3' }, [
						m(Button, { intend: 'success', onClick: save }, 'Save'),
						props.repository?.credential === 'stored' ? m(Button, { intend: 'error', onClick: removeCredential }, 'Remove Credential') : null,
					]),
				],
			),
	};
};

type PackageSourcesProps = {
	/**
	 * Called after a source was added, changed or removed.
	 */
	onChange?: () => void;
};

/**
 * PackageSources manages where packages come from: the public lists of git repositories and HTTP
 * package repositories. It is used by the settings and the workshop.
 */
export default (): m.Component<PackageSourcesProps> => {
	let state: PackageRepositories | null = null;

	const load = (attrs?: PackageSourcesProps) =>
		API.exec<PackageRepositories>(API.GET_PACKAGE_REPOSITORIES)
			.then((res) => {
				state = res;
				attrs?.onChange?.();
			})
			.catch(error)
			.finally(m.redraw);

	// A new database has no lists yet (null).
	const lists = () => settings.value.packageRepos ?? [];

	const setLists = (lists: string[], attrs: PackageSourcesProps) => {
		// Changing the settings saves them in the background. Save explicitly as well to know when the
		// lists are stored and the cached public lists are cleared.
		settings.set({ ...settings.value, packageRepos: lists });
		store.actions
			.saveSettings()
			.then(() => attrs.onChange?.())
			.catch(error);
	};

	const addList = (attrs: PackageSourcesProps) =>
		openPromptModal({
			title: 'Add Public List',
			label: 'URL',
			description: 'URL of a public list of git package repositories.',
			placeholder: 'https://example.com/packages.json',
			buttonText: 'Add',
			onSuccess: (url) => {
				url = url.trim();
				if (url && !lists().includes(url)) {
					setLists([...lists(), url], attrs);
				}
			},
		});

	const openEdit = (repository: RepositoryView | null, attrs: PackageSourcesProps, type?: PackageRepository['type']) => {
		if (!state) return;
		pushPortal(editModal({ repository, type, credentialStore: state.credentialStore, onSaved: () => load(attrs) }));
	};

	// Git repositories open in the workshop view for git repositories, HTTP repositories in their own view.
	const browse = (repository: RepositoryView) =>
		m.route.set(repository.type === 'git' ? `/workshop-git/${encodeRouteParam(repository.url)}` : `/workshop-repository/${repository.id}`);

	const remove = (repository: RepositoryView, attrs: PackageSourcesProps) =>
		dialogWarning(`Remove '${repository.name}' and its stored credential? Installed packages are kept.`).then(() =>
			API.exec<void>(API.DELETE_PACKAGE_REPOSITORY, repository.id)
				.then(() => load(attrs))
				.catch(error),
		);

	return {
		oncreate() {
			load();
		},
		view({ attrs }) {
			return m('div', [
				m(PropertyHeader, {
					title: 'Package Sources',
					description: 'Public lists of git repositories, and HTTP and git repositories that packages can be installed from.',
					icon: 'cloud-download',
				}),
				m('div.ph3.bg-white.ba.br2.b--black-10', [
					...lists().map((url) =>
						m(
							HorizontalProperty,
							{ label: url, description: 'Public list of git repositories', bottomBorder: true, centered: true },
							m(
								Flex,
								{ justify: 'end' },
								m(IconButton, {
									intend: 'error',
									icon: 'trash',
									onClick: () =>
										dialogWarning(`Remove the public list '${url}'? Installed packages are kept.`).then(() =>
											setLists(
												lists().filter((u) => u !== url),
												attrs,
											),
										),
								}),
							),
						),
					),
					...(state?.repositories ?? []).map((repository) =>
						m(
							HorizontalProperty,
							{
								label: repository.name,
								description: `${repository.type === 'git' ? 'Git' : 'HTTP'} repository · ${repository.url} · ${credentialText[repository.credential]}`,
								bottomBorder: true,
								centered: true,
							},
							m(Flex, { justify: 'end', gap: 2 }, [
								m(IconButton, { intend: 'primary', icon: 'link', onClick: () => browse(repository) }, 'Browse'),
								m(IconButton, { icon: 'create', onClick: () => openEdit(repository, attrs) }),
								m(IconButton, { intend: 'error', icon: 'trash', onClick: () => remove(repository, attrs) }),
							]),
						),
					),
					m(Flex, { gap: 2, className: '.pv2' }, [
						m(IconButton, { icon: 'add', size: 'sm', onClick: () => openEdit(null, attrs), disabled: !state }, 'HTTP Repository'),
						m(IconButton, { icon: 'add', size: 'sm', onClick: () => openEdit(null, attrs, 'git'), disabled: !state }, 'Git Repository'),
						m(IconButton, { icon: 'add', size: 'sm', onClick: () => addList(attrs) }, 'Public List'),
					]),
				]),
			]);
		},
	};
};
