import m from 'mithril';

import { PackageRepositories, RepositoryPackage } from 'js/types/package-repository';
import * as API from 'js/core/api';
import store from 'js/core/store';

import Button from 'js/ui/shoelace/button';
import IconButton from 'js/ui/shoelace/icon-button';
import Loader from 'js/ui/shoelace/loader';

import HorizontalProperty from 'js/ui/components/horizontal-property';
import CenterContainer from 'js/ui/components/layout/center-container';
import Flex from 'js/ui/components/layout/flex';
import Base from 'js/ui/components/view-layout/base';
import Breadcrumbs from 'js/ui/components/view-layout/breadcrumbs';

import { error, success } from 'js/ui/toast';

type RepositoryProps = {
	id: string;
};

const actions: Record<RepositoryPackage['state'], { label: string; intend: 'primary' | 'success' | 'warning' }> = {
	available: { label: 'Install', intend: 'primary' },
	installed: { label: 'Reinstall', intend: 'success' },
	update: { label: 'Update', intend: 'warning' },
	replace: { label: 'Replace', intend: 'warning' },
};

const describe = (p: RepositoryPackage) => {
	const version = {
		available: p.version ? `Version ${p.version}` : '',
		installed: `Version ${p.installed} installed`,
		update: `Update from ${p.installed} to ${p.version}`,
		replace: 'An item with this id exists and will be replaced',
	}[p.state];
	return [p.description, version].filter((s) => s).join(' · ');
};

/**
 * Lists the packages of an HTTP package repository.
 */
export default (): m.Component<RepositoryProps> => {
	let name = '';
	let packages: RepositoryPackage[] | null = null;
	let problem = '';
	let installing = '';

	const load = (id: string) => {
		API.exec<PackageRepositories>(API.GET_PACKAGE_REPOSITORIES)
			.then((res) => (name = res.repositories.find((r) => r.id === id)?.name ?? id))
			.catch(error);
		API.exec<RepositoryPackage[]>(API.GET_REPOSITORY_PACKAGES, id)
			.then((res) => {
				packages = res;
				problem = '';
			})
			.catch((err) => (problem = String(err?.response ?? err?.message ?? err)))
			.finally(m.redraw);
	};

	const install = async (id: string, list: RepositoryPackage[]) => {
		for (const p of list) {
			installing = p.id;
			m.redraw();
			try {
				await API.exec<void>(API.INSTALL_REPOSITORY_PACKAGE, id, p.id);
				success(`Installed '${p.name}'`);
			} catch (err) {
				error(err as any);
				break;
			}
		}
		installing = '';
		await store.actions.loadAll(true);
		load(id);
	};

	return {
		oncreate({ attrs }) {
			load(attrs.id);
		},
		view({ attrs }) {
			const updates = (packages ?? []).filter((p) => p.state === 'update');

			let content: m.Children;
			if (problem) {
				content = m('div.pa3.bg-white.ba.br2.b--black-10', [
					m('div.f6.b.mb2', 'The repository could not be loaded'),
					m('div.f7.text-muted.lh-copy', problem),
				]);
			} else if (!packages) {
				content = m(Flex, { justify: 'center', className: '.pa4' }, m(Loader, { big: true }));
			} else {
				content = m('div', [
					m(
						Flex,
						{ justify: 'end', className: '.mb2' },
						m(
							Button,
							{ intend: 'warning', disabled: !!installing || updates.length === 0, onClick: () => install(attrs.id, updates) },
							`Update All (${updates.length})`,
						),
					),
					m(
						'div.ph3.bg-white.ba.br2.b--black-10',
						packages.length === 0
							? m('div.pv3.f7.text-muted', 'The repository offers no packages.')
							: packages.map((p) =>
									m(
										HorizontalProperty,
										{ label: `${p.name} (${p.type})`, description: describe(p), bottomBorder: true, centered: true },
										m(
											Flex,
											{ justify: 'end' },
											m(
												IconButton,
												{
													intend: actions[p.state].intend,
													icon: 'download',
													loading: installing === p.id,
													disabled: !!installing,
													onClick: () => install(attrs.id, [p]),
												},
												actions[p.state].label,
											),
										),
									),
								),
					),
				]);
			}

			return m(
				Base,
				{
					title: m(Breadcrumbs, { items: [{ link: '/workshop', label: 'Workshop' }, { label: name }] }),
					active: 'workshop',
					classNameContainer: '.pa3',
				},
				m(CenterContainer, content),
			);
		},
	};
};
