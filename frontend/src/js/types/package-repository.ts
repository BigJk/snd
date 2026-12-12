/**
 * An HTTP or git package repository. The credential is never part of it: it is stored in the
 * credential store of the operating system and can only be replaced or removed, not read.
 */
export type PackageRepository = {
	id: string;
	name: string;
	/**
	 * Empty for an HTTP repository (index URL), 'git' for a git repository (clone URL).
	 */
	type?: 'git';
	url: string;
	auth?: RepositoryAuth;
};

export type RepositoryAuth = {
	scheme: 'bearer' | 'header' | 'basic';
	header?: string;
	username?: string;
};

export type RepositoryView = PackageRepository & {
	credential: 'none' | 'stored' | 'missing' | 'unavailable';
};

export type PackageRepositories = {
	repositories: RepositoryView[];
	credentialStore: {
		name: string;
		available: boolean;
		problem?: string;
	};
};

export type RepositoryPackage = {
	id: string;
	type: 'template' | 'data source' | 'generator';
	name: string;
	description?: string;
	version?: string;
	state: 'available' | 'installed' | 'update' | 'replace';
	installed?: string;
};
