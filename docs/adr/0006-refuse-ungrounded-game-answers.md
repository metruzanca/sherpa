# Refuse ungrounded game answers

Sherpa must not answer a game fact from model memory. Early testing showed that the labeled fallback could still produce confidently wrong answers, and a wrong answer is worse than no answer for a guide bot. When the retrieved guidance and facts do not cover the question, Sherpa says it does not have a sourced answer and asks for details or offers a lookup. Rephrasing and arithmetic on grounded facts remain allowed. The cost is coverage: Sherpa will decline some questions it could have guessed at, traded for answers the clan can trust.
