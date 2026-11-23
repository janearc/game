# sample: a mutation score from some of the mutants

this is for whoever is reading a sampled mutation score and asking how
far to trust it, or why the run stopped where it did. the code is
`internal/sample`. it does no i/o and reads no clock: the caller runs
the mutants and says what became of each.

## reading the line

    99.1% (97.8 to 99.7), 212 of 3,333 run, stopped: interval, seed 7

- 99.1% is the estimate of the census score: killed over killed plus
  survived, as `game mutants` would count it if it ran every mutant.
- 97.8 to 99.7 is a 95% interval for that census score. it is not
  symmetric about the estimate, and need not be.
- 212 of 3,333 is how many mutants ran, of all the package has. those
  that would not build or are marked equivalent count as run, but sit
  outside the score, as they do in the census.
- seed is the seed of the draw. the same seed and the same mutants give
  the same order, so the same run can be made again.

stopped says why the run stopped, checked in this order:

- `every mutant`: all of them ran. the score is the census, and the
  interval has no width.
- `interval`: the half-width, (high minus low) over two, is at most
  what was asked: five points unless the budget says otherwise.
- `budget`: the cpu seconds asked for are spent. the interval is
  whatever it had come to, and may be wide.

a run still going says `running`. before anything has been killed or
has survived, the line says `no score yet`, and the interval is 0 to
100. a budget of zero or less seconds means no limit on seconds.

## what is drawn

the caller gives every mutant of the package as an id, its function
and its operator (the kind of change). the order to run them in is
made like this:

1. the functions are put in a random order, from the seed.
2. within each function the mutants are shuffled, then dealt out by
   operator: the first of each operator, in the order the operators
   first appear, then the second of each, and so on.
3. the run takes one mutant from each function in turn, in the
   function order: every function's first, then every function's
   second (the functions that have one), and so on.

so a function's first mutant is any of its mutants with equal chance,
and its first few cover as many operators as they can.

the rule this keeps, tested: no function gets its next mutant until
every function with that many has had its turn, and within a function
no operator gets a second mutant until every operator has had one. a
run stopped anywhere holds as many functions as it can.

the mutants are sorted before the draw, so the order they are given in
decides nothing. an empty id, or two mutants with one id, is refused.
so is recording an unknown id, an id twice, or a fate that is none.

## how the estimate is made

mutants in one function tend to live or die together: a function with
no test that reaches it loses every mutant in it. so the sample is
counted by function, not by mutant.

each function run so far stands for all of its mutants. within it,
each operator run stands for that operator's mutants, and the
operators reached stand for the ones not yet reached, in the
proportions they have.

so a mutant's weight is its operator's size over how many of that
operator ran, scaled so the function's weights add up to its size.
once a function has had every operator this is plain stratified
counting; once it has had every mutant, every weight is one.

the estimate is the weighted killed over the weighted killed plus
survived. it is a ratio of counts that are not negative, so it lies in 0 to 100.

## how the interval is made, and why this way

the interval is a Wilson interval: the true scores that are within
1.96 standard errors of what was seen, where the standard error is
worked out at the true score, not at the estimate. it stays inside 0
to 100 and is lopsided near either end, where mutation scores live.

a Wilson interval wants a count of independent draws. a clustered,
weighted sample is worth fewer draws than mutants run, so the count
used is an effective one, the smaller of two.

the first is what the sample shows. each function gives one value,
its weighted killed less the estimate times its weighted counted. the
spread of those values over functions is the estimate's variance, and
the count is what many independent draws would give that variance.

the second is what the functions could be worth at most, if each were
all killed or all survived: the count of functions run, discounted for
their unequal sizes by Kish's rule, (sum of sizes) squared over the
sum of squared sizes, where size is a function's weighted counted.

both are divided by the share of mutants not yet run, so the interval
closes as the run nears every mutant. at every mutant it has no width,
and the estimate is the census exactly.

why the smaller: the first is far too small a variance when few
survivors have been seen, and none when none have. the second then
holds the interval open. it gives no credit for a function's second
and later mutants beyond the share run, so it errs on the slow side.

why not the others:

- a plain Wilson over mutants treats a function's mutants as separate
  evidence. on clustered populations it held the census score in as
  few as 64% of draws; the anti-test shows it.
- an interval of the estimate plus or minus two standard errors has
  no width when no sampled mutant survived, and runs past 100.
- a cluster bootstrap costs thousands of resamples at every check, and
  it too has no width when no survivor has been seen.

## what was measured

`TestTheIntervalHoldsWhatItSays` builds 20 populations at each score,
of 250 functions of 1 to 60 mutants (3,921 on average, 15% outside the
score), with the survivors packed into a few functions, each losing 30%
to all of its counted mutants.

each population is drawn 100 times and run to the stop. held is how
often the interval held the census score.

| score | held  | mean half-width | mean run of 3,921 |
| ----- | ----- | --------------- | ----------------- |
| 99.4% | 99.5% | 4.95            | 96                |
| 95%   | 100%  | 4.96            | 194               |
| 80%   | 100%  | 5.00            | 2,068             |
| 50%   | 100%  | 5.00            | 2,726             |

on populations shaped like the measured package (3,333 mutants, 2,828
killed, 16 survived), the interval held 99.4% in 99.9% of 2,000 draws,
and the stop came after 94 mutants on average: about one run in 35.
the naive interval stopped after 48 and held in 91.5%.

the tests hold both sides. the interval must hold the census score in
at least 93% of draws, so it is not too narrow; and the mean run must
come within 3% of the runs measured here, so it is no wider than this
method makes it.

a stop at five points leaves every half-width near five, so a wider
interval shows in the run, not in the half-width.

## what it does not promise

- anything about bugs the mutator cannot make. it estimates the census
  score of this mutator on this package, nothing more.
- that the interval holds when the run is not taken from the front of
  the order. mutants run out of order, or picked by hand, are not a
  random sample. a few finishing out of order, as parallel workers do,
  has not been measured.
- speed far from 100%. at 80% and below, the cautious count means half
  or more of the mutants run before the interval is five points wide.
- 95% in every case. the populations above are the ones it was tried
  on; a package shaped very differently may hold less often.
