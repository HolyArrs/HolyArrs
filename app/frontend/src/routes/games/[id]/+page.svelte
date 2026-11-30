<script lang="ts">
	import { GamePage } from '#lib/games/index.ts';
	import { page } from '$app/state';
</script>

<GamePage id={Number(page.params.id)} />
